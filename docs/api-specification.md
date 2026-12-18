# API 명세 (v1)

- Base path: `/api/v1`. 브라우저는 web의 같은 출처 프록시(`/api/*`)를 통해 호출한다.
- 인증: `POST /auth/login`이 `kdm_session` 쿠키(HttpOnly, SameSite=Strict)를 설정한다. CLI/스크립트는 응답의 `token`을 `Authorization: Bearer <token>`으로 보낼 수 있다.
- 변경 요청(POST, DELETE)은 `Content-Type: application/json`만 받는다(CSRF 방어).
- DB 식별자는 `{namespace}/{name}`이다(응답의 `id`).

## 에러 형식

```json
{ "error": { "code": "invalid", "message": "The request has invalid fields",
             "fields": { "name": "Use 1-40 lowercase letters, digits or hyphens, starting with a letter" } } }
```

| HTTP | code | 의미 |
|---|---|---|
| 400 | bad_request | 형식이 잘못된 요청, JSON 아님 |
| 401 | unauthorized | 로그인 필요 / 토큰 만료 |
| 403 | forbidden | 관리 대상이 아닌 네임스페이스, 외부 생성 DB 삭제, 로그인 시도 초과, RBAC 부족 |
| 404 | not_found | DB 없음 |
| 409 | conflict | 같은 이름의 DB/Secret 존재 |
| 422 | invalid | 필드 검증 실패 (`fields` 포함) |
| 502 | upstream | Kubernetes/Prometheus 오류 |
| 503 | unavailable | DB Operator 미설치, 모니터링 미설정 |

## 엔드포인트

| Method | Path | 인증 | 설명 |
|---|---|---|---|
| GET | `/healthz`, `/readyz` | - | 프로브 (`/api/v1` 밖) |
| POST | `/auth/login` | - | 로그인. 5회 실패/분/주소 제한 |
| POST | `/auth/logout` | - | 쿠키 삭제 |
| GET | `/auth/me` | ✓ | 현재 사용자 |
| GET | `/system/info` | - | 버전, 데모 여부, 모니터링 제공자, 엔진별 지원 버전(`engines`), 백업 스케줄 프리셋, 지연 임계값 |
| GET | `/overview` | ✓ | 요약 수치, 상태 분포, 주의 필요 DB+진단, 최근 DB, 최근 경고, DB별 사용률 |
| GET | `/clusters` | ✓ | 연결된 클러스터 목록 (v0.1: `local` 하나) |
| GET | `/clusters/{id}` | ✓ | 노드, StorageClass, 네임스페이스, Operator 상태(`operators`; `operator`는 CloudNativePG) |
| GET | `/storageclasses` | ✓ | 생성 마법사용 |
| GET | `/namespaces` | ✓ | 관리 네임스페이스 |
| GET | `/databases?namespace=` | ✓ | DB 목록 (생략 시 전체 관리 네임스페이스) |
| POST | `/databases` | ✓ | DB 생성 → 201 + `Location` |
| POST | `/databases/preview` | ✓ | 생성 요청이 만들 리소스 YAML (생성하지 않음) |
| GET | `/databases/{ns}/{name}` | ✓ | 상세: 인스턴스, 진단, 조건 |
| PATCH | `/databases/{ns}/{name}` | ✓ | 변경할 값만 보낸다: `instances`, `resources`, `storageSize`(확장만), `parameters`(빈 문자열은 기본값으로 복귀) → 200. 동시에 바뀐 경우 409 |
| GET | `/alerts` | ✓ | 활성 알람, 규칙, 채널(비밀 값은 `********`), 기록, 고를 수 있는 조건과 채널 종류 |
| POST, PUT, DELETE | `/alerts/rules[/{id}]` | ✓ | 알람 규칙 추가, 변경, 삭제 |
| POST, PUT, DELETE | `/alerts/channels[/{id}]` | ✓ | 알람 채널 추가, 변경, 삭제. `********`를 그대로 보내면 저장된 값을 유지 |
| POST | `/alerts/channels/{id}/test` | ✓ | 시험 메시지 전송 (본문 `{}`) |
| DELETE | `/databases/{ns}/{name}` | ✓ | 본문 `{"confirm":"<name>"}` 필수 → 204 |
| GET | `/databases/{ns}/{name}/manifest` | ✓ | Operator 리소스 YAML (`managedFields` 제거) |
| GET | `/databases/{ns}/{name}/metrics?range=1h` | ✓ | `range`=15m/1h/6h/24h/7d 또는 `start`,`end`(RFC 3339, 최대 31일) |
| GET | `/databases/{ns}/{name}/events` | ✓ | 해당 DB 이벤트 |
| GET | `/events?namespace=&database=&type=&limit=` | ✓ | 이벤트 피드 (최신순, 최대 500) |

## 생성 요청

```json
POST /api/v1/databases
{
  "engine": "postgresql",
  "name": "orders",
  "namespace": "production",
  "version": "16",
  "instances": 3,
  "resources": { "cpuRequest": "2", "cpuLimit": "2", "memoryRequest": "4Gi", "memoryLimit": "4Gi" },
  "storage": { "size": "50Gi", "storageClass": "longhorn" },
  "database": "app",
  "owner": "app",
  "backup": { "enabled": true, "schedule": "daily", "retentionDays": 7, "snapshotClass": "" }
}
```

| 필드 | 규칙 | 기본값 |
|---|---|---|
| engine | `postgresql`, `mysql` | postgresql |
| name | `^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$` (접미사 고려 40자), `-mysql`로 끝날 수 없음. 엔진이 달라도 네임스페이스 안에서 유일 | 필수 |
| namespace | 관리 네임스페이스 중 하나 | 필수 |
| version | PostgreSQL 15, 16, 17 / MySQL 8.4 (문자열 또는 숫자) | 16 / 8.4 |
| instances | 1–9. MySQL은 홀수만 | 3 |
| resources | Kubernetes 수량, limit ≥ request | 500m / 1Gi (MySQL은 2Gi, 최소 2Gi), limit = request |
| storage.size | ≥ 1Gi (MySQL ≥ 2Gi) | 10Gi |
| storage.storageClass | 비우면 클러스터 기본 | "" |
| database, owner | 소문자 식별자, 예약어(postgres, template0/1, streaming_replica; MySQL은 시스템 스키마와 root, monitor 등 Operator 계정) 금지 | app |
| backup.enabled | MySQL은 아직 지원하지 않음 | false |
| backup.schedule | hourly, daily, weekly 또는 6필드 cron | daily |
| backup.retentionDays | 1–365 | 7 |

## Database 응답 (요약)

```json
{
  "id": "production/orders", "name": "orders", "namespace": "production",
  "engine": "postgresql", "version": "16", "image": "ghcr.io/cloudnative-pg/postgresql:16",
  "instances": 3, "readyInstances": 3, "status": "Healthy",
  "phase": "Cluster in healthy state", "currentPrimary": "orders-1",
  "resources": { "cpuRequest": "2", "cpuLimit": "2", "memoryRequest": "4Gi", "memoryLimit": "4Gi" },
  "storage": { "size": "50Gi", "storageClass": "longhorn" },
  "connection": { "readWriteService": "orders-rw.production.svc", "readOnlyService": "orders-ro.production.svc",
                  "port": 5432, "database": "app", "user": "app", "secretName": "orders-app" },
  "backup": { "enabled": true, "schedule": "daily", "retentionDays": 7 },
  "managed": true, "createdAt": "2026-11-18T03:12:00Z"
}
```

상세 응답은 여기에 `instanceList`, `diagnoses`(`severity`, `code`, `title`, `detail`, `action`), `conditions`를 더한다. 목록 필드는 비어 있어도 `[]`이다.

## Metrics 응답

```json
{ "start": "...", "end": "...", "stepSeconds": 30, "source": "prometheus",
  "series": { "cpu": [{ "t": 1765780000, "v": 1.42 }], "memory": [], "storage": [], "connections": [],
              "tps": [], "cacheHitRatio": [], "replicationLag": [], "walRate": [] },
  "current": { "cpu": 1.42, "replicationLag": 0.08 } }
```

PromQL은 `backend/internal/monitoring/prometheus.go`(MySQL은 `mysql.go`)의 `Queries`에 있다. MySQL의 `tps`는 초당 쿼리 수, `walRate`는 redo log 기록량이다. CNPG exporter 지표는 PodMonitor로 수집되어 `pod` 라벨을 가진다고 가정한다.
