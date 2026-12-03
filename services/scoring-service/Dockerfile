FROM python:3.12-slim

WORKDIR /app

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY app.py .
COPY pb ./pb

ENV MODEL_DIR=/app/models
ENV GRPC_PORT=9089
EXPOSE 8089 9089

CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8089"]
