import os


class Settings:
    admin_username: str = os.getenv("ADMIN_USERNAME", "admin")
    admin_password_hash: str = os.getenv("ADMIN_PASSWORD_HASH", "")
    jwt_secret: str = os.getenv("JWT_SECRET", "")
    jwt_expire_minutes: int = int(os.getenv("JWT_EXPIRE_MINUTES", "60"))
    kube_namespace: str = os.getenv("KUBE_NAMESPACE", "kubedb-demo")

    def validate(self) -> None:
        missing = [
            name
            for name, value in (
                ("ADMIN_PASSWORD_HASH", self.admin_password_hash),
                ("JWT_SECRET", self.jwt_secret),
            )
            if not value
        ]
        if missing:
            raise RuntimeError(f"Missing required environment variables: {', '.join(missing)}")


settings = Settings()
