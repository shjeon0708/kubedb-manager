#!/usr/bin/env bash
# KubeDB Manager를 내 컴퓨터에 한 번에 설치합니다. 사용법: ./quickstart.sh help
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

KIND_VERSION=v0.33.0
KUBECTL_VERSION=v1.37.0
HELM_VERSION=v3.22.1
BIN="$HOME/.local/bin"
CLUSTER=kubedb
NS=kubedb-manager
# 다른 쿠버네티스 설정(~/.kube/config)을 건드리지 않도록 별도 파일을 씁니다.
export KUBECONFIG="$HOME/.kube/kind-kubedb.yaml"
export PATH="$BIN:$PATH"
STATE="${XDG_STATE_HOME:-$HOME/.local/state}/kubedb-manager"

step() { printf '\n\033[1;36m▶ %s\033[0m\n' "$*"; }
ok()   { printf '  \033[32m✔\033[0m %s\n' "$*"; }
warn() { printf '  \033[33m!\033[0m %s\n' "$*"; }
die()  { printf '\n\033[31m✘ %s\033[0m\n' "$*" >&2; exit 1; }
has()  { command -v "$1" >/dev/null 2>&1; }
ask()  { # 터미널이 아니면 시스템을 바꾸지 않도록 항상 "아니오"로 봅니다.
  [ -t 0 ] || return 1
  local a; read -r -p "  $1 [y/N] " a; [[ "$a" =~ ^[Yy]$ ]]
}

case "$(uname -s)" in Linux) OS=linux ;; Darwin) OS=darwin ;; *) die "Linux, macOS, Windows(WSL2)에서 실행하세요." ;; esac
case "$(uname -m)" in x86_64|amd64) ARCH=amd64 ;; aarch64|arm64) ARCH=arm64 ;; *) die "지원하지 않는 CPU입니다: $(uname -m)" ;; esac

sha_check() { # <파일> <기대하는 sha256>
  local got; if has sha256sum; then got=$(sha256sum "$1"); else got=$(shasum -a 256 "$1"); fi
  [ "${got%% *}" = "$2" ] || die "다운로드한 파일이 손상됐습니다: $(basename "$1"). 다시 실행해 주세요."
}

install_tools() {
  local tmp url sum; tmp=$(mktemp -d); mkdir -p "$BIN"
  if ! has kind; then
    url="https://github.com/kubernetes-sigs/kind/releases/download/$KIND_VERSION/kind-$OS-$ARCH"
    curl -fsSL "$url" -o "$tmp/kind"; sum=$(curl -fsSL "$url.sha256sum"); sha_check "$tmp/kind" "${sum%% *}"
    install -m 755 "$tmp/kind" "$BIN/kind"
  fi
  if ! has kubectl; then
    url="https://dl.k8s.io/release/$KUBECTL_VERSION/bin/$OS/$ARCH/kubectl"
    curl -fsSL "$url" -o "$tmp/kubectl"; sum=$(curl -fsSL "$url.sha256"); sha_check "$tmp/kubectl" "${sum%% *}"
    install -m 755 "$tmp/kubectl" "$BIN/kubectl"
  fi
  if ! has helm; then
    url="https://get.helm.sh/helm-$HELM_VERSION-$OS-$ARCH.tar.gz"
    curl -fsSL "$url" -o "$tmp/helm.tgz"; sum=$(curl -fsSL "$url.sha256sum"); sha_check "$tmp/helm.tgz" "${sum%% *}"
    tar -xzf "$tmp/helm.tgz" -C "$tmp" "$OS-$ARCH/helm"
    install -m 755 "$tmp/$OS-$ARCH/helm" "$BIN/helm"
  fi
  rm -rf "$tmp"
  ok "kind, kubectl, helm 준비됨"
}

check_requirements() {
  step "1/4 필요한 프로그램 확인"
  local missing=() t
  for t in curl make tar; do has "$t" || missing+=("$t"); done
  if [ ${#missing[@]} -gt 0 ]; then
    if has apt-get && ask "${missing[*]} 이(가) 없습니다. 지금 설치할까요? (sudo 비밀번호 필요)"; then
      sudo apt-get update -qq && sudo apt-get install -y "${missing[@]}"
    else
      die "먼저 설치해 주세요: ${missing[*]}  (Ubuntu: sudo apt-get install -y ${missing[*]}, macOS: xcode-select --install)"
    fi
  fi
  if ! has docker; then
    [ "$OS" = darwin ] && die "Docker Desktop을 설치하고 실행한 뒤 다시 시도하세요: https://docs.docker.com/desktop/setup/install/mac-install/"
    if ask "Docker가 없습니다. Docker 공식 스크립트로 설치할까요? (sudo 비밀번호 필요)"; then
      curl -fsSL https://get.docker.com -o /tmp/get-docker.sh && sudo sh /tmp/get-docker.sh && sudo usermod -aG docker "$(id -un)"
      die "Docker를 설치했습니다. 로그아웃했다가 다시 로그인한 뒤 ./quickstart.sh 를 한 번 더 실행하세요."
    fi
    die "Docker가 필요합니다: https://docs.docker.com/engine/install/"
  fi
  if ! docker info >/dev/null 2>&1; then
    if [ "$OS" = darwin ]; then die "Docker Desktop을 실행한 뒤 다시 시도하세요."; fi
    die "Docker에 접속할 수 없습니다. 아래를 실행하고 다시 로그인한 뒤 재시도하세요.
    sudo systemctl start docker
    sudo usermod -aG docker \$USER"
  fi
  ok "Docker 준비됨"
  install_tools
}

create_cluster() {
  step "2/4 연습용 쿠버네티스 만들기 (약 1~3분)"
  mkdir -p "$(dirname "$KUBECONFIG")"
  local clusters; clusters=$(kind get clusters 2>/dev/null || true)
  if [[ $'\n'"$clusters"$'\n' == *$'\n'"$CLUSTER"$'\n'* ]]; then
    kind export kubeconfig --name "$CLUSTER" >/dev/null 2>&1
    ok "이미 있는 '$CLUSTER' 클러스터를 사용합니다"
    run_logged make kind-operators
    ok "PostgreSQL, MySQL Operator 준비됨"
    return
  fi
  local config=deploy/examples/kind.yaml limit
  limit=$(cat /proc/sys/fs/inotify/max_user_instances 2>/dev/null || echo 512)
  if [ "$limit" -lt 512 ]; then
    if ask "서버 3대 구성에는 커널 설정(inotify) 변경이 필요합니다. 지금 바꿀까요? (아니오: 1대로 설치)"; then
      sudo sysctl -q fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288
    else
      config=deploy/examples/kind-single.yaml
      warn "서버 1대 구성으로 설치합니다"
    fi
  fi
  run_logged make kind-up KIND_CONFIG="$config"
  ok "쿠버네티스와 PostgreSQL, MySQL Operator 준비됨"
}

# Ubuntu의 mysql-server 패키지가 설치한 AppArmor 프로필은 kind 컨테이너 안의 mysqld에도 적용되어
# 설정 파일을 읽지 못하게 합니다. 그러면 MySQL이 계속 재시작됩니다.
check_apparmor() {
  local profile=/etc/apparmor.d/usr.sbin.mysqld
  if [ ! -e "$profile" ] || [ -e /etc/apparmor.d/disable/usr.sbin.mysqld ]; then return; fi
  [ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" = Y ] || return 0
  warn "이 컴퓨터에 설치된 MySQL의 보안 프로필(AppArmor)이 켜져 있어, 여기서 만드는 MySQL DB가 시작되지 않습니다. (PostgreSQL은 괜찮습니다)"
  local fix="ln -sf $profile /etc/apparmor.d/disable/ && apparmor_parser -R $profile"
  if ask "프로필을 끌까요? 이 컴퓨터에 직접 설치한 MySQL의 추가 보호가 꺼집니다. (sudo 비밀번호 필요)"; then
    sudo sh -c "$fix" || warn "프로필을 끄지 못했습니다"
  else
    warn "MySQL을 쓰려면 나중에 실행하세요: sudo sh -c '$fix'"
  fi
}

run_logged() { # 긴 출력은 파일에 남기고, 실패했을 때만 보여 줍니다.
  mkdir -p "$STATE"
  if ! "$@" >"$STATE/install.log" 2>&1; then
    tail -n 30 "$STATE/install.log" >&2
    die "설치에 실패했습니다. 전체 기록: $STATE/install.log"
  fi
}

install_app() {
  step "3/4 KubeDB Manager 설치 (처음에는 약 3~5분)"
  run_logged make kind-install
  ok "설치됨"
}

password() {
  kubectl --context "kind-$CLUSTER" -n "$NS" get secret kubedb-manager-auth -o jsonpath='{.data.admin-password}' | base64 -d
  echo
}

forward_pid() { # 이 스크립트가 띄운 포트 연결이 살아 있으면 "PID 포트"를 출력합니다.
  local pid port args
  [ -f "$STATE/forward" ] || return 0
  read -r pid port <"$STATE/forward"
  args=$(ps -p "$pid" -o args= 2>/dev/null || true)
  if [[ "$args" == *"port-forward svc/kubedb-manager-web"* ]]; then echo "$pid $port"; fi
}

close_forward() {
  local pid port
  if read -r pid port < <(forward_pid); then kill "$pid" 2>/dev/null || true; fi
  rm -f "$STATE/forward"
}

open_console() {
  step "4/4 접속 준비"
  local port=${PORT:-8080} pid; mkdir -p "$STATE"
  close_forward
  while (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; do port=$((port + 1)); done
  nohup kubectl --context "kind-$CLUSTER" -n "$NS" port-forward svc/kubedb-manager-web "$port:80" >"$STATE/forward.log" 2>&1 </dev/null &
  pid=$!; echo "$pid $port" >"$STATE/forward"
  for _ in $(seq 20); do
    curl -fs -o /dev/null "http://127.0.0.1:$port/login" && break
    kill -0 "$pid" 2>/dev/null || { cat "$STATE/forward.log" >&2; die "접속 준비에 실패했습니다."; }
    sleep 1
  done
  cat <<EOF

  ┌─ 준비가 끝났습니다 ──────────────────────────
  │ 주소      http://localhost:$port
  │ 아이디    admin
  │ 비밀번호  $(password)
  └──────────────────────────────────────────────

  접속이 끊겼을 때     ./quickstart.sh open
  모두 지울 때         ./quickstart.sh delete
EOF
  if [ -n "${SSH_CONNECTION:-}" ]; then
    cat <<EOF

  SSH로 접속한 서버에 설치했습니다. 내 PC의 새 터미널에서 아래를 실행해 두고 주소를 여세요.
    ssh -N -p <SSH 포트> -L $port:127.0.0.1:$port $(id -un)@<서버 주소>
EOF
  fi
}

delete_all() {
  warn "'$CLUSTER' 연습용 클러스터와 그 안의 DB 데이터가 모두 삭제됩니다."
  [ "${1:-}" = --yes ] || ask "정말 삭제할까요?" || die "취소했습니다. (확인 없이 지우려면: ./quickstart.sh delete --yes)"
  close_forward
  kind delete cluster --name "$CLUSTER"
  rm -f "$KUBECONFIG"
  ok "삭제했습니다"
}

case "${1:-install}" in
  install)  check_requirements; check_apparmor; create_cluster; install_app; open_console ;;
  open)     open_console ;;
  password) password ;;
  status)   kubectl --context "kind-$CLUSTER" get nodes
            kubectl --context "kind-$CLUSTER" -n "$NS" get pods
            kubectl --context "kind-$CLUSTER" get clusters.postgresql.cnpg.io -A
            kubectl --context "kind-$CLUSTER" get perconaservermysqls.ps.percona.com -A ;;
  delete)   delete_all "${2:-}" ;;
  help|-h|--help)
    cat <<'EOF'
사용법: ./quickstart.sh [명령]

  (없음)     필요한 프로그램 확인 → 쿠버네티스 생성 → 설치 → 접속 정보 안내
  open       웹 화면에 다시 연결하고 주소와 비밀번호를 보여 줍니다
  password   관리자 비밀번호를 보여 줍니다
  status     설치 상태를 보여 줍니다
  delete     연습용 클러스터를 지웁니다 (안의 DB도 삭제)

환경 변수: PORT=9090 ./quickstart.sh open   접속 포트 바꾸기
EOF
    ;;
  *) die "모르는 명령입니다: $1 (./quickstart.sh help)" ;;
esac
