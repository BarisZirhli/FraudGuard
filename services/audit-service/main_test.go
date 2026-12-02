package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuditEndpointsAndSSEStream(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := NewAuditBroker(50)
	srv := httptest.NewServer(newRouter(broker, logger))
	defer srv.Close()

	// 1. Connect SSE client
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/audit/stream", nil)
	if err != nil {
		t.Fatalf("build stream req: %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %s", ct)
	}

	reader := bufio.NewReader(resp.Body)

	// Read initial snapshot event
	line1, _ := reader.ReadString('\n')
	if !strings.Contains(line1, "event: snapshot") {
		t.Fatalf("expected snapshot event, got %q", line1)
	}
	_, _ = reader.ReadString('\n') // data line
	_, _ = reader.ReadString('\n') // blank line

	// 2. Publish a new audit event via POST
	evBody := `{"transaction_id":"TX-SSE-1","card_token":"tok_1234****abcd","amount_try":4500,"decision":"DECLINE","tier":"L5_DECLINE_BLOCK","gate":"LAYER_0_SHORT_CIRCUIT","triggered_rules":["R002_BLOCKLIST_MATCH"]}`
	postResp, err := srv.Client().Post(srv.URL+"/api/v1/audit/events", "application/json", bytes.NewBufferString(evBody))
	if err != nil {
		t.Fatalf("post event failed: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", postResp.StatusCode)
	}

	// 3. Verify SSE client receives live audit_event
	evLine, _ := reader.ReadString('\n')
	dataLine, _ := reader.ReadString('\n')
	if !strings.Contains(evLine, "event: audit_event") || !strings.Contains(dataLine, "TX-SSE-1") {
		t.Fatalf("expected live audit_event for TX-SSE-1, got %q / %q", evLine, dataLine)
	}

	// 4. Verify GET /api/v1/audit/declines returns the stored event
	listResp, err := srv.Client().Get(srv.URL + "/api/v1/audit/declines")
	if err != nil {
		t.Fatalf("get declines failed: %v", err)
	}
	defer listResp.Body.Close()

	var listPayload struct {
		Items []AuditEvent `json:"items"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listPayload); err != nil {
		t.Fatalf("decode declines failed: %v", err)
	}
	if len(listPayload.Items) != 1 || listPayload.Items[0].TransactionID != "TX-SSE-1" {
		t.Fatalf("expected 1 stored event TX-SSE-1, got %+v", listPayload.Items)
	}
}
