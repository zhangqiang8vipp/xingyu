"""Local OpenAI-compatible embedding sidecar for XINGYU.

Runs a small CPU embedding model (fastembed/ONNX) inside the compose network so the engine's
query embedding costs a few milliseconds instead of a 200-500ms external API round trip.

Endpoints:
  GET  /healthz
  POST /v1/embeddings   {"model": "...", "input": "text" | ["text", ...]}
"""

import json
import os
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from fastembed import TextEmbedding

MODEL_NAME = os.environ.get("EMBEDDING_MODEL", "BAAI/bge-small-zh-v1.5")
QUERY_PREFIX = os.environ.get("EMBEDDING_QUERY_PREFIX", "")
if not QUERY_PREFIX and "bge" in MODEL_NAME.lower() and "zh" in MODEL_NAME.lower() and "v1.5" in MODEL_NAME.lower():
    # Official BGE v1.5 Chinese retrieval instruction. fastembed's query_embed() is a no-op for
    # this model (cos(raw, query_embed) == 1.0), so apply the prefix explicitly.
    QUERY_PREFIX = "为这个句子生成表示以用于检索相关文章："
HOST = os.environ.get("EMBEDDING_HOST", "0.0.0.0")
PORT = int(os.environ.get("EMBEDDING_PORT", "8080"))
MAX_BODY_BYTES = 16 * 1024 * 1024

print(f"[embedding] loading model {MODEL_NAME}", flush=True)
_t0 = time.time()
_model = TextEmbedding(model_name=MODEL_NAME)
_model_lock = threading.Lock()
print(f"[embedding] model ready in {time.time() - _t0:.2f}s", flush=True)


def embed_texts(texts: list[str], is_query: bool = False) -> list[list[float]]:
    if not texts:
        return []
    # ONNX runtime already parallelizes internally; serialize calls so concurrent HTTP requests
    # do not oversubscribe the small VPS CPU allocation. Single-query latency is ~6ms.
    with _model_lock:
        if is_query and QUERY_PREFIX:
            # BGE v1.5 retrieval models are trained asymmetrically: queries carry an instruction
            # prefix while passages stay raw. The engine marks query requests with
            # X-Xingyu-Embedding-Role: query.
            texts = [QUERY_PREFIX + t for t in texts]
        # Keep small batches to avoid padding/attention blowups on the 2-core ARM VPS.
        vectors = list(_model.embed(texts, batch_size=8))
    return [[float(x) for x in vec] for vec in vectors]


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        print("[embedding] " + (fmt % args), flush=True)

    def _send(self, status: int, payload: dict):
        body = json.dumps(payload, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.split("?", 1)[0] in ("/healthz", "/health"):
            self._send(200, {"status": "ok", "model": MODEL_NAME})
            return
        self._send(404, {"error": "not found"})

    def do_POST(self):
        if self.path.split("?", 1)[0] not in ("/v1/embeddings", "/embeddings"):
            self._send(404, {"error": "not found"})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if length <= 0 or length > MAX_BODY_BYTES:
                self._send(400, {"error": "invalid content length"})
                return
            req = json.loads(self.rfile.read(length))
            raw_input = req.get("input")
            if isinstance(raw_input, str):
                inputs = [raw_input]
            elif isinstance(raw_input, list) and all(isinstance(x, str) for x in raw_input):
                inputs = raw_input
            else:
                self._send(400, {"error": "input must be a string or string array"})
                return
            if not inputs:
                self._send(400, {"error": "input is empty"})
                return
            is_query = self.headers.get("X-Xingyu-Embedding-Role", "").lower() == "query"
            vectors = embed_texts(inputs, is_query=is_query)
            data = [
                {"object": "embedding", "index": i, "embedding": vec}
                for i, vec in enumerate(vectors)
            ]
            self._send(
                200,
                {
                    "object": "list",
                    "data": data,
                    "model": MODEL_NAME,
                    "usage": {"prompt_tokens": 0, "total_tokens": 0},
                },
            )
        except Exception as exc:  # noqa: BLE001
            print(f"[embedding] error: {exc}", flush=True)
            self._send(500, {"error": str(exc)})


class Server(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True


if __name__ == "__main__":
    srv = Server((HOST, PORT), Handler)
    print(f"[embedding] listening on {HOST}:{PORT}", flush=True)
    srv.serve_forever()