# 로드맵

| 마일스톤 | 기간 | 범위 | 상태 |
|---|---|---|---|
| 1. 기반 | 1–2주 | Go API, Next.js 디자인 시스템, Kubernetes 연결, 데모 모드, Helm, CI | ✅ |
| 2. DB 관리 | 3–4주 | 생성 마법사, 목록·상세, 삭제 보호, Pod/PVC 상태, YAML 탭 | ✅ |
| 3. 운영 | 5–6주 | 진단, 이벤트 피드, Prometheus 지표, Overview | ✅ (기본) |
| 3+. 운영 확장 | | 스케일(인스턴스 수·스토리지 확장)과 PostgreSQL 파라미터 편집 ✅, switchover, 재시작 | ⏳ |
| 3++. 모니터링·알람 | | Prometheus 함께 설치, 화면에서 정하는 알람 규칙과 전송 채널 | ✅ |
| 3+++. MySQL | | Percona Operator 연동으로 생성·수정·삭제·지표·알람 ✅, 백업(S3) ⏳ | ✅ (기본) |
| 4. 백업·복구 | 7–8주 | Backup CR 목록·수동 백업, 오브젝트 스토리지(Barman Cloud plugin), 보관 기간 정리, **새 DB로 복구 마법사**, PITR | ⏳ |
| 5. 안정성·보안 | 9–10주 | Metadata DB(감사 로그·사용자), OIDC, 역할(viewer/operator/admin), informer 캐시, envtest·kind E2E, Playwright | ⏳ |
| 6. 공개 | 11–12주 | Helm 저장소(GitHub Pages), 이미지 서명, 문서 사이트, 데모 영상, v0.1.0 | ⏳ |

## 하지 않는 것 (v0.x)

MongoDB, Kubernetes 클러스터 생성, 자체 Operator, 자체 모니터링 엔진·스토리지, AI 자동 튜닝, 멀티 클러스터(구조만 대비).

## 이름

"KubeDB"는 AppsCode의 제품명과 겹친다. 공개 전에 이름을 확정한다. 코드에서는 라벨(`app.kubernetes.io/managed-by`), 어노테이션 접두사(`kubedb-manager.io/`), 이미지·차트 이름, 쿠키(`kdm_session`), 환경 변수(`KDM_*`)만 바꾸면 된다(`backend/internal/kube/client.go`, `database/cnpg.go`, Helm 차트).
