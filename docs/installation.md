# 설치 가이드

## 1. 사전 요구 사항

- Kubernetes 1.28 이상, 기본 StorageClass
- [CloudNativePG](https://cloudnative-pg.io/) Operator
- (MySQL을 쓸 때) [Percona Operator for MySQL](https://docs.percona.com/percona-operator-for-mysql/ps/) 1.3.0
- Helm 3
- (선택) CSI VolumeSnapshotClass — 스냅샷 백업용

CloudNativePG 설치 (버전은 최신 릴리스를 확인):

```bash
kubectl apply --server-side -f https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/release-1.25/releases/cnpg-1.25.1.yaml
kubectl -n cnpg-system rollout status deploy/cnpg-controller-manager
```

MySQL도 쓸 때만 (이 콘솔은 1.3.0 기준으로 리소스를 만든다):

```bash
helm install ps-operator ps-operator --repo https://percona.github.io/percona-helm-charts/ --version 1.3.0 \
  --namespace percona-mysql --create-namespace --set watchAllNamespaces=true --wait
```

## 2. KubeDB Manager 설치

```bash
helm install kubedb-manager deploy/helm/kubedb-manager \
  --namespace kubedb-manager --create-namespace \
  --set 'managedNamespaces={databases}'
```

MySQL Operator를 설치했다면 `--set mysqlOperator.namespace=percona-mysql`을 더하면 Clusters 화면에 상태가 나온다.

차트 저장소를 GitHub Pages로 공개한 뒤에는 다음처럼 설치한다(주소는 공개 후 확정).

```bash
helm repo add kubedb-manager https://shjeon0708.github.io/kubedb-manager
helm install kubedb-manager kubedb-manager/kubedb-manager -n kubedb-manager --create-namespace
```

## 3. 접속

```bash
kubectl -n kubedb-manager get secret kubedb-manager-auth -o jsonpath='{.data.admin-password}' | base64 -d; echo
kubectl -n kubedb-manager port-forward svc/kubedb-manager-web 8080:80
```

포트포워드는 HTTP이므로 쿠키가 전송되도록 `--set secureCookie=false`로 설치해야 로그인할 수 있다. 운영에서는 TLS Ingress를 쓴다(`deploy/examples/values-production.yaml`).

## 4. 주요 값

| 값 | 기본값 | 설명 |
|---|---|---|
| `managedNamespaces` | `[databases]` | DB를 만들 수 있는 네임스페이스. 각각에 Role 생성 |
| `createNamespaces` | `true` | 네임스페이스가 없으면 생성 |
| `operator.namespace` | `cnpg-system` | Operator 상태 확인 위치 |
| `mysqlOperator.namespace` | `""` | MySQL Operator 상태 확인 위치. 있는 네임스페이스만 지정 |
| `auth.existingSecret` | `""` | `admin-password-hash`, `jwt-secret` 키를 가진 Secret |
| `monitoring.prometheus.enabled` | `true` | 지표와 알람용 Prometheus를 함께 설치 (PVC 8Gi, 15일 보관) |
| `monitoring.prometheusURL` | `""` | 이미 쓰는 Prometheus 주소. 지정하면 함께 설치하지 않는다. DB Pod의 `metrics` 포트와 kubelet을 수집해야 한다 |
| `ingress.*` | 비활성 | 호스트, TLS Secret |
| `secureCookie` | `true` | HTTP 테스트 때만 false |
| `demo` | `false` | 샘플 데이터 모드 |

## 5. 로컬에서 체험 (클러스터 없이)

```bash
make dev-api   # 터미널 1: 데모 모드 API (:8080)
make dev-web   # 터미널 2: 웹 (:3000)
```

http://localhost:3000 에서 `admin` / `demo`로 로그인한다.

## 6. kind로 전체 흐름 시험

필요한 프로그램 설치부터 접속까지 한 번에 하려면 `./quickstart.sh`를 쓴다. 아래는 같은 일을 단계별로 하는 방법이다.

```bash
make kind-up        # kind 클러스터 + CloudNativePG + Percona Operator
make kind-install   # 이미지 빌드 → kind 로드 → Helm 설치
```

기본 설정은 노드 3개다. `fs.inotify.max_user_instances`가 512보다 작으면 kubelet이 `too many open files`로 종료되므로 `make kind-up`이 먼저 멈추고 안내한다. 한도를 올리거나 단일 노드로 실행한다.

```bash
sudo sysctl fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288
# 또는
make kind-up KIND_CONFIG=deploy/examples/kind-single.yaml
```

`make kind-*`는 항상 `kind-kubedb` 컨텍스트에만 적용한다. 단, `kind create cluster`가 현재 컨텍스트를 `kind-kubedb`로 바꾸므로, 다른 클러스터를 함께 쓰는 환경이면 `export KUBECONFIG=$HOME/.kube/kind-kubedb.yaml`처럼 파일을 분리한 뒤 실행한다.

## 문제 해결

| 증상 | 확인 |
|---|---|
| `Docker에 접속할 수 없습니다` | Docker Desktop이 켜져 있는지 확인. Linux는 `sudo usermod -aG docker $USER` 후 다시 로그인 |
| 브라우저에서 `localhost`가 안 열림 | `./quickstart.sh open`. 다른 서버에 설치했다면 안내된 `ssh -L` 명령을 내 PC에서 실행 |
| kind에서 DB가 1개만 뜨고 `HTTP communication issue` | kind Pod 대역이 서버의 다른 쿠버네티스와 겹침. `deploy/examples/kind.yaml`의 `podSubnet`을 쓰지 않는 대역으로 변경 |
| 스토리지 크기를 바꿀 수 없음 | StorageClass의 `allowVolumeExpansion`이 `true`여야 한다. kind 기본 스토리지는 지원하지 않는다 |
| MySQL이 계속 재시작되고 `Admin interface`가 로그에 없음 | 호스트(Ubuntu)에 `mysql-server`가 설치되어 있으면 그 AppArmor 프로필이 kind 안의 `mysqld`에도 적용된다. 아래 [MySQL과 AppArmor](#mysql과-apparmor) 참고 |
| MySQL이 `OOMKilled` | 메모리를 늘린다. 버퍼 풀과 임시 테이블 한도는 메모리에 맞춰 자동으로 다시 계산된다. `innodb_buffer_pool_size`를 직접 정했다면 값을 줄이거나 비워 기본값으로 되돌린다 |
| MySQL 생성 시 "not installed" | `kubectl get crd perconaservermysqls.ps.percona.com` |
| Clusters 화면에 Operator "not installed" | `kubectl get crd clusters.postgresql.cnpg.io` |
| DB 생성 시 403 | 네임스페이스가 `managedNamespaces`에 있는지, RoleBinding이 생성됐는지 |
| 인스턴스 Progressing에서 멈춤 | Instances 탭의 PVC 상태(Pending이면 StorageClass), Events 탭 |
| 로그인 후 바로 로그인 화면으로 돌아감 | HTTP 접속인데 `secureCookie=true` |
| 지표 "not configured" | `monitoring.prometheusURL`, CNPG `spec.monitoring.enablePodMonitor` |

### MySQL과 AppArmor

`./quickstart.sh`가 감지해서 물어본다. 직접 끄려면(호스트에 설치한 MySQL의 추가 보호가 꺼진다):

```bash
sudo sh -c 'ln -sf /etc/apparmor.d/usr.sbin.mysqld /etc/apparmor.d/disable/ && apparmor_parser -R /etc/apparmor.d/usr.sbin.mysqld'
```

DB를 다시 만들거나 Pod를 지우면 정상으로 시작한다.
