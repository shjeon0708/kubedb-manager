# 개발 가이드

## 구조

```
backend/    Go API (cmd/server, internal/*)
frontend/   Next.js 16 App Router 콘솔
deploy/     Helm 차트, 예시 values, kind 설정
docs/       설계 문서
```

## 빠른 시작

```bash
make dev-api    # KDM_DEMO=true, 로그인 admin / demo
make dev-web    # http://localhost:3000
```

데모 모드는 client-go fake 클라이언트에 샘플 DB 6개(정상, 복제 지연, OOMKilled 레플리카, 백업 실패 등)를 넣고, 새로 만든 DB는 시뮬레이터가 몇 초에 걸쳐 Primary → Replica 순서로 준비 상태로 만든다. 지표는 생성된 값이며 화면에 그렇게 표시된다.

실제 클러스터에 붙이려면 `KDM_DEMO` 없이 실행한다. 로컬 kubeconfig를 사용한다.

```bash
cd backend
KDM_ADMIN_PASSWORD_HASH='<bcrypt>' KDM_JWT_SECRET="$(openssl rand -hex 32)" \
KDM_NAMESPACES=databases KDM_SECURE_COOKIE=false go run ./cmd/server
```

## 환경 변수 (API)

| 변수 | 기본값 | 설명 |
|---|---|---|
| `KDM_LISTEN_ADDR` | `:8080` | |
| `KDM_ADMIN_USERNAME` | `admin` | |
| `KDM_ADMIN_PASSWORD_HASH` | (필수) | bcrypt |
| `KDM_JWT_SECRET` | (필수) | 32바이트 이상 |
| `KDM_SESSION_TTL_MINUTES` | `60` | |
| `KDM_SECURE_COOKIE` | `true` | |
| `KDM_NAMESPACES` | `kubedb-demo` | 쉼표 구분 |
| `KDM_OPERATOR_NAMESPACE` | `cnpg-system` | |
| `KDM_PROMETHEUS_URL` | | |
| `KDM_DEMO` | `false` | |

웹은 `KDM_API_URL`(기본 `http://localhost:8080`)만 읽는다. 요청 시점에 읽으므로 이미지 하나로 어디든 배포된다.

## 테스트

```bash
make test   # go test -race ./... + vitest
make lint   # go vet, golangci-lint, eslint, tsc, helm lint
```

- `internal/database`: 검증 표, CNPG 변환 왕복, 상태 매핑, 생성 롤백(fake reactor로 실패 주입), 삭제 보호, 진단.
- `internal/api`: 데모 클러스터에 실제 핸들러를 띄운 통합 테스트(인증, 로그인 제한, 수명 주기, JSON 강제, Overview).
- `internal/monitoring`: 범위 파싱, PromQL 범위 한정, Prometheus 응답 처리(httptest).

## 새 지표 추가

1. `internal/monitoring/monitoring.go`에 키 추가, `prometheus.go`의 `Queries`에 PromQL, `demo.go`에 생성식.
2. `frontend/lib/types.ts`의 `MetricKey`, `frontend/lib/metrics.ts`에 라벨·포맷.

## Next.js 버전 주의

`frontend/`는 Next.js 16.5를 쓴다. `middleware`는 `proxy.ts`로 바뀌었고, 동적 `params`는 Promise다. 코드를 바꾸기 전에 `frontend/node_modules/next/dist/docs/`를 확인한다(`frontend/AGENTS.md`).
