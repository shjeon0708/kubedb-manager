from pydantic import BaseModel, Field


class ClusterCreate(BaseModel):
    name: str = Field(
        pattern=r"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$",
        description="Kubernetes-safe cluster name (lowercase, digits, hyphen)",
    )
    instances: int = Field(default=3, ge=1, le=5)
    storage_size: str = Field(default="5Gi", pattern=r"^\d+(Gi|Mi)$")
    storage_class: str = Field(default="local-path", pattern=r"^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$")
    database: str = Field(default="appdb", pattern=r"^[a-z_][a-z0-9_]{0,62}$")
    owner: str = Field(default="appuser", pattern=r"^[a-z_][a-z0-9_]{0,62}$")
