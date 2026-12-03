import secrets
from typing import NoReturn

from fastapi import HTTPException
from kubernetes import client
from kubernetes.client.rest import ApiException

from app.core.config import settings
from app.kube.client import CNPG_GROUP, CNPG_PLURAL, CNPG_VERSION, core_api, custom_api
from app.schemas.cluster import ClusterCreate


def _raise_from_api(exc: ApiException, action: str) -> NoReturn:
    if exc.status == 404:
        raise HTTPException(status_code=404, detail="Cluster not found")
    if exc.status == 409:
        raise HTTPException(status_code=409, detail="Resource already exists")
    raise HTTPException(status_code=502, detail=f"Kubernetes API error during {action}: {exc.reason}")


def _summarize(obj: dict) -> dict:
    meta = obj.get("metadata", {})
    spec = obj.get("spec", {})
    status = obj.get("status", {})
    return {
        "name": meta.get("name"),
        "namespace": meta.get("namespace"),
        "created_at": meta.get("creationTimestamp"),
        "instances": spec.get("instances"),
        "storage_size": spec.get("storage", {}).get("size"),
        "ready_instances": status.get("readyInstances", 0),
        "phase": status.get("phase"),
        "current_primary": status.get("currentPrimary"),
    }


def _create_secret(name: str, username: str, password: str) -> None:
    body = client.V1Secret(
        metadata=client.V1ObjectMeta(name=name, namespace=settings.kube_namespace),
        type="kubernetes.io/basic-auth",
        string_data={"username": username, "password": password},
    )
    core_api().create_namespaced_secret(settings.kube_namespace, body)


def _cleanup_secrets(names: list[str]) -> None:
    for name in names:
        try:
            core_api().delete_namespaced_secret(name, settings.kube_namespace)
        except ApiException:
            pass


def _cluster_manifest(req: ClusterCreate, superuser_secret: str, app_secret: str) -> dict:
    return {
        "apiVersion": f"{CNPG_GROUP}/{CNPG_VERSION}",
        "kind": "Cluster",
        "metadata": {
            "name": req.name,
            "namespace": settings.kube_namespace,
            "labels": {"app.kubernetes.io/managed-by": "kubedb-manager"},
        },
        "spec": {
            "instances": req.instances,
            "storage": {"storageClass": req.storage_class, "size": req.storage_size},
            "superuserSecret": {"name": superuser_secret},
            "bootstrap": {
                "initdb": {
                    "database": req.database,
                    "owner": req.owner,
                    "secret": {"name": app_secret},
                }
            },
            "affinity": {
                "enablePodAntiAffinity": True,
                "topologyKey": "kubernetes.io/hostname",
                "podAntiAffinityType": "preferred",
            },
        },
    }


def list_clusters() -> list[dict]:
    try:
        resp = custom_api().list_namespaced_custom_object(
            CNPG_GROUP, CNPG_VERSION, settings.kube_namespace, CNPG_PLURAL
        )
    except ApiException as exc:
        _raise_from_api(exc, "list")
    return [_summarize(item) for item in resp.get("items", [])]


def get_cluster(name: str) -> dict:
    try:
        obj = custom_api().get_namespaced_custom_object(
            CNPG_GROUP, CNPG_VERSION, settings.kube_namespace, CNPG_PLURAL, name
        )
    except ApiException as exc:
        _raise_from_api(exc, "get")
    return _summarize(obj)


def create_cluster(req: ClusterCreate) -> dict:
    superuser_secret = f"{req.name}-superuser"
    app_secret = f"{req.name}-app"
    created: list[str] = []
    try:
        _create_secret(superuser_secret, "postgres", secrets.token_urlsafe(24))
        created.append(superuser_secret)
        _create_secret(app_secret, req.owner, secrets.token_urlsafe(24))
        created.append(app_secret)
        obj = custom_api().create_namespaced_custom_object(
            CNPG_GROUP,
            CNPG_VERSION,
            settings.kube_namespace,
            CNPG_PLURAL,
            _cluster_manifest(req, superuser_secret, app_secret),
        )
    except ApiException as exc:
        # Roll back secrets created in this request so a failed call leaves nothing behind.
        _cleanup_secrets(created)
        _raise_from_api(exc, "create")
    return _summarize(obj)


def delete_cluster(name: str) -> dict:
    try:
        custom_api().delete_namespaced_custom_object(
            CNPG_GROUP, CNPG_VERSION, settings.kube_namespace, CNPG_PLURAL, name
        )
    except ApiException as exc:
        _raise_from_api(exc, "delete")
    _cleanup_secrets([f"{name}-superuser", f"{name}-app"])
    return {"deleted": name}
