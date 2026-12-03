from fastapi import APIRouter, Depends, status

from app.core.security import get_current_user
from app.schemas.cluster import ClusterCreate
from app.services import cluster_service

router = APIRouter()


@router.get("")
def list_clusters(_: str = Depends(get_current_user)) -> list[dict]:
    return cluster_service.list_clusters()


@router.post("", status_code=status.HTTP_201_CREATED)
def create_cluster(req: ClusterCreate, _: str = Depends(get_current_user)) -> dict:
    return cluster_service.create_cluster(req)


@router.get("/{name}")
def get_cluster(name: str, _: str = Depends(get_current_user)) -> dict:
    return cluster_service.get_cluster(name)


@router.delete("/{name}")
def delete_cluster(name: str, _: str = Depends(get_current_user)) -> dict:
    return cluster_service.delete_cluster(name)
