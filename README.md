# KubeDB Manager

Kubernetes 위의 PostgreSQL을 **YAML 없이** 만들고, 상태·복제·성능을 한 화면에서 보고, 위험한 작업은 안전장치를 거쳐 실행하는 오픈소스 DB 운영 콘솔입니다.

> 이름은 임시입니다. "KubeDB"는 AppsCode의 제품명과 겹치므로 공개 전에 바꿉니다 ([로드맵](docs/roadmap.md#이름)).

![Overview](docs/images/overview.png)

## 무엇이 다른가

- **DB 중심**: Pod·PVC가 아니라 "orders DB의 Replica 2가 OOMKilled로 재시작 중"처럼 DB 단위로 보여 주고, 원인과 조치를 함께 제시합니다.
- **Kubernetes-native**: Pod를 직접 만들지 않습니다. [CloudNativePG](https://cloudnative-pg.io/) `Cluster` CR을 만들고, 장애 조치·복제·업그레이드는 Operator가 맡습니다. 콘솔은 상태를 복제해 저장하지 않고 항상 Kubernetes에서 읽습니다.
- **쉬움**: 5단계 생성 마법사(기본 정보 → 리소스 → 스토리지 → 백업 → 검토). 최종 YAML은 검토 단계에서 확인만 합니다.
- **안전**: 삭제는 이름 재입력, 콘솔이 만든 DB만 삭제 가능, 비밀번호는 Secret에만 저장되고 API·로그에 노출되지 않습니다. 복구는 새 DB로만 진행합니다(v0.2).
- **통일된 상태**: Healthy / Progressing / Warning / Degraded / Failed / Unknown 6단계를 모든 화면에서 같은 색·아이콘으로 씁니다.

| DB 상세 | 생성 마법사 |
|---|---|
| ![Database detail](docs/images/database-detail.png) | ![Create wizard](docs/images/create-wizard.png) |
| **지표 (Prometheus)** | **라이트 테마** |
| ![Metrics](docs/images/metrics.png) | ![Light theme](docs/images/overview-light.png) |

## 기능 (v0.1)

| 화면 | 내용 |
|---|---|
| Overview | DB 수, 상태 분포, 주의가 필요한 DB와 진단, 최근 경고 이벤트, DB별 CPU·메모리·스토리지 사용률 |
| Databases | 검색·상태 필터·정렬, 5단계 생성 마법사 |
| Database 상세 | Overview / Instances / Metrics / Configuration / Backups / Events / YAML 탭, 연결 정보, 삭제 |
| Monitoring | DB 선택 + 기간(15분–7일) 별 CPU, 메모리, 스토리지, 연결 수, TPS, 캐시 적중률, 복제 지연, WAL |
| Backup & Recovery | DB별 스케줄 백업 상태 |
| Events | 원인·조치가 붙은 이벤트 피드 (OOM, 장애 조치, 스케줄링 실패, 스토리지, 백업) |
| Clusters | 노드·압박 상태, StorageClass, 관리 네임스페이스, Operator 버전 |
| Settings | 시스템 정보, 모니터링 연결, 상태 기준 |

## 빠르게 체험 (클러스터 불필요)

Go 1.24, Node.js 22 필요.

```bash
make dev-api
```

```bash
make dev-web
```

http://localhost:3000 에서 `admin` / `demo`로 로그인합니다. 데모 모드는 복제 지연, OOMKilled, 백업 실패 같은 상황이 담긴 샘플 DB를 보여 주고, 새로 만든 DB가 Primary → Replica 순서로 준비되는 과정을 흉내 냅니다.

## Kubernetes에 설치

CloudNativePG를 먼저 설치한 뒤:

```bash
helm install kubedb-manager deploy/helm/kubedb-manager \
  --namespace kubedb-manager --create-namespace \
  --set 'managedNamespaces={databases}'
```

자세한 내용은 [설치 가이드](docs/installation.md). kind로 전체 흐름을 시험하려면 `make kind-up && make kind-install`.

## 아키텍처

```
Browser ──► web (Next.js) ──/api/*──► api (Go, client-go) ──► Kubernetes API ──► CloudNativePG Operator ──► PostgreSQL Pods
                                            └──────────────► Prometheus (선택)
```

| 영역 | 기술 |
|---|---|
| Frontend | Next.js 16 (App Router), TypeScript, Tailwind CSS v4, Radix UI, TanStack Query, Recharts, Lucide |
| Backend | Go 1.24, client-go (dynamic client로 CNPG CR), net/http, slog, JWT + bcrypt |
| DB 엔진 | CloudNativePG Operator |
| 배포 | Helm, distroless/non-root 이미지, GitHub Actions |

## 문서

- [아키텍처](docs/architecture.md)
- [UI 설계](docs/ui-design.md)
- [API 명세](docs/api-specification.md)
- [보안](docs/security.md)
- [설치](docs/installation.md)
- [개발 가이드](docs/development.md)
- [로드맵](docs/roadmap.md)

## 상태

v0.1 개발 중. 백업 목록·수동 백업과 새 DB로 복구 마법사, 스케일·설정 변경, OIDC/역할, Metadata DB(감사 로그)는 [로드맵](docs/roadmap.md)에 있습니다.

## 라이선스

Apache-2.0 (예정)
