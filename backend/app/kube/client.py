from kubernetes import client, config

CNPG_GROUP = "postgresql.cnpg.io"
CNPG_VERSION = "v1"
CNPG_PLURAL = "clusters"

_config_loaded = False


def _load_config() -> None:
    """Use in-cluster config when running in a pod, kubeconfig when running locally."""
    global _config_loaded
    if _config_loaded:
        return
    try:
        config.load_incluster_config()
    except config.ConfigException:
        config.load_kube_config()
    _config_loaded = True


def custom_api() -> client.CustomObjectsApi:
    _load_config()
    return client.CustomObjectsApi()


def core_api() -> client.CoreV1Api:
    _load_config()
    return client.CoreV1Api()
