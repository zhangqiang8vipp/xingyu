FROM python:3.11-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    HF_HUB_DISABLE_TELEMETRY=1

ARG EMBEDDING_MODEL=BAAI/bge-small-zh-v1.5
ENV EMBEDDING_MODEL=${EMBEDDING_MODEL}

WORKDIR /app

RUN pip install --no-cache-dir fastembed==0.10.0

# Bake the model into the image so container start/restart never depends on Hugging Face.
RUN python -c "import os; from fastembed import TextEmbedding; TextEmbedding(model_name=os.environ['EMBEDDING_MODEL'])"

COPY server.py /app/server.py

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=5 \
  CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz', timeout=3)"

CMD ["python", "/app/server.py"]