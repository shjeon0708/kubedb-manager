# 아키텍처

KubeDB Manager는 **Kubernetes에 PostgreSQL과 MySQL을 만들고 운영하는 웹 콘솔**이다. 데이터베이스를 직접 실행하지 않는다. 사용자의 의도를 CloudNativePG(CNPG) Custom Resource로 바꿔 쓰고, 실제 생성·복제·Failover는 Operator가 맡는다.

## 1. 구성 요소

```mermaid
flowchart LR
  U[Browser] -->|HTTPS, 세션 쿠키| W[web: Next.js<br/>/api 프록시]
  W -->|HTTP, 클러스터 내부| A[api: Go]
  A -->|client-go| K[(Kubernetes API)]
  A -->|PromQL| P[(Prometheus)]
  K --> O[CloudNativePG Operator]
  O --> PG[(PostgreSQL Pods + PVC)]
  P -. scrape .-> PG
```

| 구성 요소 | 역할 | 위치 |
|---|---|---|
| web | UI 렌더링, `/api/*`를 API로 프록시(같은 출처 → HttpOnly 쿠키 유지, CORS 불필요) | `frontend/` |
| api | 인증, 입력 검증, CNPG 리소스 생성/삭제, 상태 해석·진단, 지표 조회, 감사 로그 | `backend/` |
| CloudNativePG | PostgreSQL Pod·PVC·Service 생성, 복제, 자동 Failover, 백업 실행 | 클러스터에 별도 설치 |
| Percona Operator for MySQL | MySQL Pod·PVC·Service 생성, Group Replication, 자동 Failover | 클러스터에 별도 설치 (선택) |
| Prometheus | CNPG exporter와 kubelet 지표 수집 | 선택 (없으면 지표 화면만 비활성) |

## 2. 백엔드 패키지

```
backend/
├── cmd/server            진입점: 설정 로드, 의존성 조립, graceful shutdown
└── internal/
    ├── api               HTTP 라우팅(Go 1.22 ServeMux), 에러 매핑, 보안 헤더, 로그인 제한
    ├── auth              bcrypt 로그인, HS256 세션 토큰, 인증 미들웨어
    ├── database          요청 → CNPG Cluster 변환, 상태 매핑, 진단, 생성/삭제 서비스
    ├── cluster           노드, StorageClass, Operator 설치 상태, 관리 네임스페이스
    ├── events            Kubernetes 이벤트 → DB별 장애 피드(원인 추정·조치 포함)
    ├── monitoring        Prometheus Provider / Demo Provider / Disabled
    ├── status            공통 상태 체계 (Healthy … Unknown)
    ├── apperr            서비스 에러 → HTTP 상태 코드 매핑
    ├── audit             감사 로그 인터페이스 (v0.1: 구조화 로그)
    ├── kube              client-go 클라이언트, GVR·라벨 상수
    ├── demo              fake 클라이언트 + Operator 시뮬레이터
    └── config            환경 변수 설정
```

서비스는 `kube.Clients`(typed + dynamic 인터페이스)만 의존한다. 그래서 테스트와 데모 모드는 client-go fake 클라이언트를 그대로 꽂아 쓰고, 운영 코드 경로를 바꾸지 않는다.

## 3. DB 생성 흐름

```mermaid
sequenceDiagram
  actor User
  participant Web
  participant API
  participant K8s as Kubernetes API
  participant CNPG as CloudNativePG
  User->>Web: 생성 마법사 5단계
  Web->>API: POST /api/v1/databases/preview (YAML 미리보기)
  Web->>API: POST /api/v1/databases
  API->>API: 검증 (이름, 네임스페이스 허용 목록, 버전, 수량, 백업)
  API->>K8s: Secret 2개 생성 (superuser, app; 비밀번호 무작위)
  API->>K8s: Cluster CR 생성
  alt 실패
    API->>K8s: 이번 요청에서 만든 Secret 삭제 (롤백)
  end
  API->>K8s: Secret ownerReferences = Cluster (삭제 시 GC)
  API->>K8s: ScheduledBackup 생성 (백업 사용 시)
  K8s-->>CNPG: watch
  CNPG->>K8s: Primary → Replica 순서로 Pod/PVC 생성, status 갱신
  Web->>API: GET /databases/{ns}/{name} (진행 중엔 3초 간격)
```

## 4. 상태와 진단

CNPG의 `status.phase`는 자유 문자열이다. `database.clusterStatus`가 이를 공통 6단계 상태로 바꾼다.

| 조건 | 상태 |
|---|---|
| phase 없음, 생성 10분 이내 | Progressing |
| phase 없음, 10분 경과 | Unknown |
| healthy, ready = instances | Healthy |
| healthy, 0 < ready < instances | Warning |
| healthy, ready = 0 | Failed |
| Failing over / Switchover | Degraded |
| Unable / cannot / fail | Failed |
| 그 밖 (Setting up primary 등) | Progressing |

여기에 두 가지가 더해진다.

- **Pod 수준 보정**: 운영자가 healthy라 해도 Pod가 OOMKilled 이력이나 3회 이상 재시작이 있으면 Warning.
- **복제 지연**: Prometheus의 `cnpg_pg_replication_lag` 최대값이 3초 이상이면 Warning, 10초 이상이면 Degraded. 목록·상세·Overview가 같은 규칙을 쓴다(목록은 한 번의 PromQL로 전체 DB를 조회).

`Diagnose`는 상태에 **원인 설명과 확인할 항목**을 붙인다: 준비되지 않은 인스턴스, PVC Pending, OOMKilled, 잦은 재시작, Failover 진행, 단일 인스턴스, 복제 지연.

## 5. 데이터는 어디에 두는가

| 데이터 | 저장 위치 | 비고 |
|---|---|---|
| DB 설정·상태 | CNPG `Cluster` spec/status | 단일 진실 공급원. 복사본을 두지 않는다 |
| Pod·PVC·이벤트 | Kubernetes API | 요청 시 조회 |
| DB 비밀번호 | Kubernetes Secret | API 응답에 포함하지 않음 |
| 백업 정책 | `ScheduledBackup` + Cluster 어노테이션(보관 기간) | |
| 지표 | Prometheus | |
| 관리자 계정·JWT 키 | Kubernetes Secret (Helm 생성) | |
| 감사 로그 | v0.1: stdout 구조화 로그 → v0.2: Metadata DB | `audit.Logger` 인터페이스 뒤에 숨김 |
| 사용자·역할·클러스터 연결 | v0.2: Metadata DB (PostgreSQL) | 멀티 유저/멀티 클러스터 단계에서 도입 |

v0.1은 Metadata DB 없이 동작한다. 저장할 것이 감사 로그뿐인 단계에서 DB를 하나 더 운영하게 만드는 것은 설치 난이도만 올린다. 사용자·RBAC를 도입하는 v0.2에서 추가한다.

## 6. 주요 설계 결정

| 결정 | 이유 |
|---|---|
| Go + client-go | Kubernetes 생태계 표준. fake 클라이언트·envtest로 테스트, 이후 CLI/컨트롤러 확장 |
| 엔진마다 Operator 하나 | PostgreSQL은 CloudNativePG, MySQL은 Percona(Group Replication). `database/engine.go`가 엔진 경계 — 다른 Operator도 같은 구조로 추가 |
| Dynamic client로 CRD 접근 | CNPG Go 모듈 의존 없이 버전 차이에 덜 민감 |
| 관리 네임스페이스 허용 목록 | RBAC를 네임스페이스 Role로 한정, 요청 단계에서도 차단 |
| `managed-by` 라벨이 있는 DB만 삭제 | 외부에서 만든 클러스터는 읽기 전용 |
| 삭제 시 이름 재입력 | 위험 작업 보호 (API에서도 강제) |
| 복구는 새 DB로만 | 운영 DB 덮어쓰기 사고 방지 |
| web이 API를 프록시 | 쿠키를 HttpOnly·SameSite=Strict로 유지, CORS 제거, API는 ClusterIP만 |
| 데모 모드 | 클러스터 없이 전체 UI 체험 → 포트폴리오 데모, 프론트 개발 |
