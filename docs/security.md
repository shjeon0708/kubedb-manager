# 보안 설계

## 위협과 대응

| 위협 | 대응 |
|---|---|
| 관리 권한 탈취 | bcrypt 해시만 저장, 로그인 실패 시 사용자/비밀번호 중 무엇이 틀렸는지 알리지 않음, 사용자 이름 비교는 상수 시간 + 항상 bcrypt 수행(타이밍 차이 제거), 주소당 분당 5회 실패 제한 |
| 세션 탈취 / XSS | 세션은 HttpOnly 쿠키라 스크립트가 읽을 수 없음. React가 출력 이스케이프, `dangerouslySetInnerHTML` 미사용 |
| CSRF | 쿠키 `SameSite=Strict` + 변경 요청은 `application/json`만 허용(HTML 폼으로 보낼 수 없는 타입) |
| 토큰 위조 | HS256만 허용(`alg: none` 거부), `exp` 필수, 비밀키 32바이트 이상 검증 후 기동 |
| 클릭재킹, MIME 스니핑 | `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, API 응답 `Cache-Control: no-store` |
| 과도한 Kubernetes 권한 | 관리 네임스페이스마다 Role(PostgreSQL·MySQL Operator CR, Backup CR, Secret get/create/patch/delete, Pod/PVC/Event 읽기). 클러스터 범위는 노드·StorageClass 읽기와 지정 네임스페이스 get만. Secret `list`는 주지 않음 |
| 다른 팀 네임스페이스 접근 | RBAC 외에 API가 요청 단계에서 허용 목록 검사(403) |
| 외부에서 만든 DB 삭제 | `app.kubernetes.io/managed-by=kubedb-manager` 라벨 없는 DB는 삭제 거부 |
| 실수로 삭제 | 이름 재입력 확인을 UI와 API 모두에서 강제, 감사 로그 기록 |
| DB 비밀번호 노출 | 무작위 32바이트 생성 → Secret에만 저장. API 응답·로그에 포함하지 않음(Secret 이름과 조회 명령만 안내) |
| 실패한 생성이 남기는 Secret | Cluster 생성 실패 시 이번 요청에서 만든 Secret 삭제. 성공 시 Secret에 ownerReference를 걸어 DB와 함께 GC |
| 오픈 리다이렉트 | 로그인 후 `next`는 `/`로 시작하고 `//`가 아닌 경로만 허용 |
| 내부 오류 정보 노출 | 사용자에게는 정리된 메시지만, 원인은 서버 로그에만 |
| 요청 본문 남용 | 본문 1 MiB 제한, 알 수 없는 필드 거부, 서버 읽기/쓰기 타임아웃 |
| 컨테이너 탈출 범위 | distroless/non-root 이미지, `readOnlyRootFilesystem`, capabilities 전부 drop, seccomp RuntimeDefault, web Pod는 ServiceAccount 토큰 미탑재 |
| API 직접 노출 | API Service는 ClusterIP. 외부에는 web만 노출 |

## 감사 로그

로그인 성공/실패, DB 생성, DB 삭제를 `{"audit":true,"user","action","target","result","remote"}` 형식으로 stdout에 남긴다. 요청 본문은 기록하지 않는다. v0.2에서 Metadata DB에 저장하고 Settings에서 조회한다.

## 운영 시 권장 사항

- TLS가 있는 Ingress 뒤에 두고 `secureCookie: true`(기본) 유지.
- `auth.existingSecret`으로 직접 만든 Secret을 쓰거나, 설치 후 생성된 비밀번호를 비밀번호 관리자로 옮긴다.
- 관리 네임스페이스는 DB 전용으로 분리한다.
- StorageClass reclaim 정책이 `Delete`이면 DB 삭제 시 데이터가 사라진다. 운영 DB에는 `Retain` 클래스나 백업을 사용한다.

## 알려진 한계 (v0.1)

- 단일 관리자 계정. 역할 구분·OIDC는 v0.2.
- 로그인 제한은 프로세스 메모리 기반(API 레플리카 1개 전제). 프록시 뒤라 주소 단위가 web Pod 주소로 합쳐질 수 있다.
- 토큰 폐기 목록이 없어 로그아웃해도 발급된 토큰은 만료(기본 60분)까지 유효하다.

## MySQL

- 앱 계정은 만들 때 정한 DB 하나에만 권한을 갖는다. root와 Operator 계정의 비밀번호는 Operator가 `<이름>-secrets`에 만든다.
- 지표 수집 컨테이너는 Operator의 `monitor` 계정으로 같은 Pod 안에서만 접속하고, 지표 포트(9104)는 클러스터 안에서 인증 없이 열린다.

## 알람과 모니터링

- 알람 채널의 웹훅 주소, 토큰, SMTP 비밀번호는 `<release>-alerts` Secret에만 저장하고 API와 로그에 내보내지 않는다. API의 ServiceAccount는 설치 네임스페이스에서 이 Secret 하나만 읽고 쓴다.
- 로그인한 관리자는 웹훅 주소를 자유롭게 정할 수 있고, 요청은 API Pod에서 나간다. 내부망 접근을 막으려면 NetworkPolicy로 API Pod의 외부 통신을 제한한다.
- 함께 설치되는 Prometheus는 관리 네임스페이스의 Pod 목록과 노드 지표(`nodes/metrics`)만 읽는다. 클러스터 안에서는 인증 없이 조회할 수 있으므로 필요하면 NetworkPolicy로 제한한다.
