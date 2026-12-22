#!/bin/sh
# Offline startup contract. All four tools are local test doubles.
set -eu
tmp=$(mktemp -d)
trap 'rm -f "$tmp/kubectl" "$tmp/k3d" "$tmp/docker" "$tmp/go" "$tmp/log" "$tmp/doc"; rmdir "$tmp"' EXIT
export LOG="$tmp/log" DOC="$tmp/doc" PATH="$tmp:$PATH"
cat > "$tmp/kubectl" <<'SH'
#!/bin/sh
set -eu
tool=$(basename "$0")
echo "$tool $*" >> "$LOG"
case "$tool" in
    docker) if [ "$1" = version ]; then echo linux/amd64; fi; exit 0 ;;
    k3d) if [ "$SCENE" = conflict ]; then echo 'k8sgpt-lab 1/1'; fi; exit 0 ;;
    go) exit 0 ;;
esac
[ "$1 $2 $3 $4" = '--context k3d-k8sgpt-lab -n opsdesk-lab-1223' ] || exit 2
shift 4
case "$*" in
    "config get-contexts -o name") case "$SCENE" in fresh|conflict) ;; *) echo k3d-k8sgpt-lab ;; esac ;;
    "get namespace "*--ignore*) case "$SCENE" in fresh) ;; denied) exit 1 ;; *) echo namespace/opsdesk-lab-1223 ;; esac ;;
    "get namespace "*) if [ "$SCENE" = foreign ]; then echo unknown; else echo opsdesk-lab; fi ;;
    "get rolebinding "*) if [ "$SCENE" = granted ]; then echo rolebinding/opsdesk-lab-patch; fi ;;
    "get deployment "*) case "$SCENE" in resume) ;; upgrade) echo opsdesk-local:0.1.1 ;; *) echo opsdesk-local:0.2.0 ;; esac ;;
    "get pod/sample "*) if [ "$SCENE" != resume ]; then echo pod/sample; fi ;;
    "get configmap/"*) echo "$2" ;;
    "create -f -") cat > "$DOC" ;;
    "create -f deploy/oncall/00-lab.yaml"|"apply -f deploy/oncall/10-agent.yaml"|"rollout "*|"port-forward "*) ;;
    *) exit 9 ;;
esac
SH
for tool in docker go k3d; do cp "$tmp/kubectl" "$tmp/$tool"; done
chmod +x "$tmp"/kubectl "$tmp"/go "$tmp"/docker "$tmp"/k3d
for SCENE in fresh resume upgrade reuse foreign denied granted conflict; do
    export SCENE
    : > "$LOG"
    if sh deploy/oncall/start.sh >/dev/null 2>&1; then
        grep -q 'port-forward --address 127.0.0.1 deployment/opsdesk 18090:8090' "$LOG"
        case "$SCENE" in
            fresh)
                grep -q 'cluster create k8sgpt-lab .*--kubeconfig-switch-context=false' "$LOG"
                grep -q 'image import opsdesk-local:0.2.0 busybox:1.37.0' "$LOG"
                grep -q 'create -f deploy/oncall/00-lab.yaml' "$LOG" ;;
            resume)
                grep -q '^kind: Pod$' "$DOC"
                if grep -q '^kind: ConfigMap' "$DOC"; then exit 1; fi ;;
            upgrade)
                grep -q 'apply -f deploy/oncall/10-agent.yaml' "$LOG"
                if grep -q '00-lab' "$LOG"; then exit 1; fi ;;
            reuse) if grep -Eq 'apply|create|build|import|restart' "$LOG"; then exit 1; fi ;;
            *) exit 1 ;;
        esac
    else
        case "$SCENE" in foreign|denied|granted|conflict) ;; *) cat "$LOG"; exit 1 ;; esac
        if grep -Eq 'apply|create|build|import|port-forward' "$LOG"; then exit 1; fi
    fi
    if grep -q '20-lab-executor' "$LOG"; then exit 1; fi
    echo "ok: $SCENE"
done
