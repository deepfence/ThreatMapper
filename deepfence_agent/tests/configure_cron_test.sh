#!/bin/bash
# Checks that configure_cron in the agent start scripts keeps existing
# crontab entries and adds the logrotate job only once.
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
AGENT_DIR="$(dirname "$SCRIPT_DIR")"
SCRIPTS=(
    "binary-install-scripts/start_deepfence_agent.sh"
    "agent-binary/start-df-services-fargate.sh"
    "start_cloud_agent.sh"
    "start_agent.sh"
)

failures=0
WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

run_case() {
    local script="$1"
    local case_dir
    case_dir="$WORK_DIR/$(echo "$script" | tr '/' '_')"
    local bin_dir="$case_dir/bin"
    local crontab_file="$case_dir/crontab"
    mkdir -p "$bin_dir" "$case_dir/install/etc/logrotate.d"
    touch "$case_dir/install/etc/logrotate.d/fenced_logrotate.conf"
    echo "0 3 * * * /usr/local/bin/backup.sh" > "$crontab_file"

    cat > "$bin_dir/crontab" <<STUB
#!/bin/bash
if [ "\$1" = "-l" ]; then
    [ -s "$crontab_file" ] || { echo "no crontab for user" >&2; exit 1; }
    cat "$crontab_file"
elif [ "\$1" = "-" ]; then
    cat > "$crontab_file.new" && mv "$crontab_file.new" "$crontab_file"
fi
STUB
    printf '#!/bin/bash\n"$@"\n' > "$bin_dir/sudo"
    printf '#!/bin/bash\nexit 0\n' > "$bin_dir/service"
    printf '#!/bin/bash\nexit 0\n' > "$bin_dir/chmod"
    printf '#!/bin/bash\nexit 0\n' > "$bin_dir/sed"
    printf '#!/bin/bash\ncat\n' > "$bin_dir/envsubst"
    printf '#!/bin/bash\necho /usr/sbin/logrotate\n' > "$bin_dir/which"
    /bin/chmod +x "$bin_dir"/*

    local func
    func="$(/bin/sed -n '/^configure_cron() {/,/^}/p' "$AGENT_DIR/$script")"
    if [ -z "$func" ]; then
        echo "FAIL: $script: configure_cron not found"
        failures=$((failures + 1))
        return
    fi

    (
        export PATH="$bin_dir:$PATH"
        export DF_INSTALL_DIR="$case_dir/install"
        eval "$func"
        configure_cron
        configure_cron
    ) >/dev/null 2>&1

    if ! grep -qF "/usr/local/bin/backup.sh" "$crontab_file"; then
        echo "FAIL: $script: existing crontab entry was removed"
        failures=$((failures + 1))
        return
    fi
    local count
    count="$(grep -c "fenced_logrotate.conf" "$crontab_file")"
    if [ "$count" -ne 1 ]; then
        echo "FAIL: $script: expected 1 logrotate entry, found $count"
        failures=$((failures + 1))
        return
    fi
    echo "PASS: $script"
}

for script in "${SCRIPTS[@]}"; do
    run_case "$script"
done

[ "$failures" -eq 0 ]
