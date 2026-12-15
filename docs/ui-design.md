# UI 설계

방향: **Supabase + AWS RDS 스타일의 SaaS 콘솔**. 어두운 기본 테마, 고정 사이드바, 얇은 테두리 카드, 넉넉한 여백. RDS의 "인스턴스 목록 → 요약 패널 → 탭" 흐름과 Supabase의 차분한 다크 UI를 따른다.

## 레이아웃

```
┌──────────────┬───────────────────────────────────────────────────────┐
│ KubeDB Mgr   │ [● in-cluster v1.31] [All namespaces ▾] DEMO   🔔 ☀ A │
├──────────────┼───────────────────────────────────────────────────────┤
│ WORKSPACE    │ Breadcrumb                                            │
│  Overview    │ Title                                    [Primary CTA]│
│  Clusters    │ Description                                           │
│  Databases   │                                                       │
│  Backups     │  ┌ card ─────────┐ ┌ card ─────────┐                  │
│ OPERATIONS   │  │               │ │               │                  │
│  Monitoring  │  └───────────────┘ └───────────────┘                  │
│  Events      │                                                       │
│ SYSTEM       │                                                       │
│  Settings    │                                                       │
└──────────────┴───────────────────────────────────────────────────────┘
```

- 상단: 클러스터 선택(멀티 클러스터 대비 자리), 네임스페이스 범위(Databases/Events/Monitoring/Backups에 적용, localStorage 유지), 경고 알림, 테마, 사용자 메뉴.
- 1024px 미만에서는 사이드바가 햄버거 드로어로 바뀐다. 모바일은 상태 확인용, 생성·설정은 데스크톱 최적화.

## 상태 체계

모든 화면(대시보드, 목록, 상세, 알림, 이벤트)이 같은 6단계를 쓴다. 색만으로 구분하지 않고 **아이콘 + 라벨 + 색**을 함께 쓴다.

| 상태 | 색 | 아이콘 | 의미 |
|---|---|---|---|
| Healthy | 초록 `#0aac23` | CheckCircle | 정상 |
| Progressing | 파랑 `#338ced` | Loader (회전) | 작업 진행 중 |
| Warning | 노랑 `#fbb315` | TriangleAlert | 주의 필요 |
| Degraded | 주황 `#f18a59` | CircleDashed | 일부 기능 이상 |
| Failed | 빨강 `#dc3c3d` | XCircle | 실패 |
| Unknown | 회색 `#8a8f98` | HelpCircle | 확인 불가 |

정의: `frontend/lib/status.ts`, 백엔드 `internal/status`.

## 화면

| 화면 | 경로 | 핵심 |
|---|---|---|
| 로그인 | `/login` | 데모 모드 안내, `next` 파라미터는 같은 사이트 경로만 허용 |
| Overview | `/overview` | 요약 카드 4개 · 주의 필요 DB와 진단 · DB별 리소스 사용률(CPU/메모리/스토리지 대비 limit, 연결 수, 복제 지연) · 최근 생성 · 최근 경고 |
| Clusters | `/clusters` | 연결 상태, Operator 설치/버전, 노드(압박 조건), StorageClass(기본·확장·reclaim), 관리 네임스페이스의 Pod/PVC |
| Databases | `/databases` | 검색, 상태 필터, 컬럼 정렬, 외부 생성 DB 표시 |
| 생성 마법사 | `/databases/new` | 5단계(기본 정보 → 인스턴스 → 스토리지 → 백업 → 검토). 프리셋(Development/Standard/Production HA), 토폴로지 미리보기, 단계별 검증, 서버 필드 에러를 해당 단계로 되돌림, **적용될 CNPG YAML 미리보기** |
| DB 상세 | `/databases/{ns}/{name}` | 헤더(상태·버전·인스턴스·생성 시각) + 탭 7개: Overview(진단, 요약, 접속 정보), Instances(역할·재시작·마지막 종료 사유·노드·PVC), Metrics, Configuration(조건 포함), Backups, Events, YAML. `?tab=`로 딥링크 |
| Monitoring | `/monitoring` | DB 선택 + 시간 범위(15m/1h/6h/24h/7d), 지표 8종 스몰 멀티플 |
| Events | `/events` | 유형·카테고리·DB 필터, 이벤트마다 "추정 원인 / 할 일" |
| Backups | `/backups` | 보호된 DB 수, 정책 표, 최근 백업 활동, 복구 정책(새 DB로만) |
| Settings | `/settings` | 계정·Kubernetes·모니터링·시스템 설정 표시(v0.1은 Helm 값으로 설정) |

## 차트 규칙

- 지표 하나당 차트 하나(스몰 멀티플). **이중 축을 쓰지 않는다.**
- 단일 시리즈라 범례 없이 카드 제목이 이름을 말한다. 값은 텍스트 색으로 표시.
- 크로스헤어 + 툴팁, 2px 선, 연한 영역 채움, 옅은 가로 그리드만.
- 복제 지연 차트에는 경고 임계값(3s) 기준선.
- 사용률 막대는 75% 노랑, 90% 빨강, 퍼센트 숫자를 항상 함께 표시.

## 위험 작업 UX

- 삭제: 영향(Pod, Secret, reclaim 정책에 따른 데이터 삭제)과 백업 여부를 보여주고 **DB 이름을 입력해야** 버튼이 활성화. API도 같은 확인값을 요구.
- KubeDB Manager가 만들지 않은 DB는 삭제 버튼 대신 "read-only" 표시.
- 복구는 새 DB로만 제공(마일스톤 4).
