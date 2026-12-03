from fastapi import FastAPI

from app.api import auth, clusters
from app.core.config import settings

settings.validate()

app = FastAPI(title="KubeDB Manager", version="0.1.0")

app.include_router(auth.router, prefix="/api/auth", tags=["auth"])
app.include_router(clusters.router, prefix="/api/clusters", tags=["clusters"])


@app.get("/api/health", tags=["health"])
def health() -> dict:
    return {"status": "ok"}
