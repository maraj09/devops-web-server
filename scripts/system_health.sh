#!/usr/bin/env bash
set -euo pipefail

cpu_ceiling=90
ram_ceiling=85
disk_ceiling=80
log_sink="health_log.txt"
byte_cap=1048576
emit_json=false

print_guide() {
  cat <<'EOF'
Usage: system_health.sh [OPTIONS]

Checks CPU, memory, disk mounts, load average, and top 5 memory processes.
Appends timestamped entries to health_log.txt and rotates logs automatically.

Options:
  --cpu <percent>     CPU warning threshold (default: 90)
  --mem <percent>     Memory warning threshold (default: 85)
  --disk <percent>    Disk warning threshold (default: 80)
  --log-file <path>   Log file path (default: health_log.txt)
  --max-size <bytes>  Max log size before rotation (default: 1048576)
  --json              Output entry as JSON
  -h, --help          Show this help text

Exit codes:
  0  Healthy
  1  Warning (threshold exceeded)
  2  Critical (metric >= 95% or threshold + 10%)
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --cpu)      cpu_ceiling="$2"; shift 2 ;;
    --mem)      ram_ceiling="$2"; shift 2 ;;
    --disk)     disk_ceiling="$2"; shift 2 ;;
    --log-file) log_sink="$2"; shift 2 ;;
    --max-size) byte_cap="$2"; shift 2 ;;
    --json)     emit_json=true; shift ;;
    -h|--help)  print_guide; exit 0 ;;
    *)          echo "Unknown flag: $1" >&2; print_guide >&2; exit 2 ;;
  esac
done

sample_cpu_load() {
  local u1 n1 s1 i1 w1 r1 q1 t1 u2 n2 s2 i2 w2 r2 q2 t2
  local idle_a idle_b sum_a sum_b delta_sum delta_idle
  read -r _ u1 n1 s1 i1 w1 r1 q1 t1 _ < /proc/stat
  sleep 0.2
  read -r _ u2 n2 s2 i2 w2 r2 q2 t2 _ < /proc/stat

  idle_a=$((i1 + w1))
  idle_b=$((i2 + w2))
  sum_a=$((u1 + n1 + s1 + idle_a + r1 + q1 + t1))
  sum_b=$((u2 + n2 + s2 + idle_b + r2 + q2 + t2))

  delta_sum=$((sum_b - sum_a))
  delta_idle=$((idle_b - idle_a))
  if [[ "$delta_sum" -le 0 ]]; then
    echo "0"
    return
  fi
  awk -v s="$delta_sum" -v d="$delta_idle" 'BEGIN { printf "%.0f", ((s - d) * 100) / s }'
}

sample_ram_used() {
  awk '/^MemTotal:/ { t=$2 } /^MemAvailable:/ { a=$2 } END { printf "%.0f", (t > 0 ? ((t - a) * 100) / t : 0) }' /proc/meminfo
}

sample_load_triad() {
  awk '{ print $1, $2, $3 }' /proc/loadavg
}

scan_disk_mounts() {
  if df -P -x tmpfs -x devtmpfs -x squashfs -x overlay >/dev/null 2>&1; then
    df -P -x tmpfs -x devtmpfs -x squashfs -x overlay | awk 'NR>1 { gsub(/%/, "", $5); print $6, $5 }'
  else
    df -P | awk 'NR>1 { gsub(/%/, "", $5); print $6, $5 }'
  fi
}

top_memory_hogs() {
  ps -eo pid=,comm=,%mem= --sort=-%mem | head -n 5
}

trim_old_logs() {
  local current_bytes
  [[ -f "$log_sink" ]] || return 0
  current_bytes=$(wc -c < "$log_sink" | tr -d ' ')
  if [[ "$current_bytes" -ge "$byte_cap" ]]; then
    mv -f "${log_sink}.2" "${log_sink}.3" 2>/dev/null || true
    mv -f "${log_sink}.1" "${log_sink}.2" 2>/dev/null || true
    mv -f "$log_sink" "${log_sink}.1"
  fi
}

verdict_code=0
alert_notes=()

evaluate_reading() {
  local metric_name="$1"
  local reading="$2"
  local warn_at="$3"
  local crit_at=$((warn_at + 10))
  [[ "$crit_at" -gt 95 ]] && crit_at=95
  [[ "$warn_at" -gt "$crit_at" ]] && crit_at="$warn_at"

  if [[ "$reading" -ge "$crit_at" ]]; then
    alert_notes+=("[WARNING] CRITICAL: ${metric_name} at ${reading}% (critical >= ${crit_at}%)")
    verdict_code=2
  elif [[ "$reading" -gt "$warn_at" ]]; then
    alert_notes+=("[WARNING] ${metric_name} at ${reading}% (threshold > ${warn_at}%)")
    [[ "$verdict_code" -lt 1 ]] && verdict_code=1
  fi
}

stamp_utc=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
cpu_pct=$(sample_cpu_load)
ram_pct=$(sample_ram_used)
load_triad=$(sample_load_triad)
mount_rows=$(scan_disk_mounts)
hog_rows=$(top_memory_hogs)

evaluate_reading "CPU" "$cpu_pct" "$cpu_ceiling"
evaluate_reading "Memory" "$ram_pct" "$ram_ceiling"

while IFS=' ' read -r mount_pt used_pct; do
  [[ -n "${mount_pt:-}" ]] || continue
  [[ "${used_pct:-}" =~ ^[0-9]+$ ]] && evaluate_reading "Disk (${mount_pt})" "$used_pct" "$disk_ceiling"
done <<< "$mount_rows"

verdict_label="healthy"
[[ "$verdict_code" -eq 1 ]] && verdict_label="warning"
[[ "$verdict_code" -eq 2 ]] && verdict_label="critical"

if [[ ${#alert_notes[@]} -gt 0 ]]; then
  for note in "${alert_notes[@]}"; do
    if [[ "$emit_json" == "true" ]]; then
      echo "$note" >&2
    else
      echo "$note"
    fi
  done
fi

trim_old_logs

if [[ "$emit_json" == "true" ]]; then
  mounts_json=""
  while IFS=' ' read -r mount_pt used_pct; do
    [[ -n "${mount_pt:-}" ]] || continue
    [[ -n "$mounts_json" ]] && mounts_json+=","
    mounts_json+=$(printf '{"mount":"%s","used_percent":%s}' "$mount_pt" "$used_pct")
  done <<< "$mount_rows"

  hogs_json=""
  while read -r pid_num cmd_name mem_pct; do
    [[ -n "${pid_num:-}" ]] || continue
    [[ -n "$hogs_json" ]] && hogs_json+=","
    hogs_json+=$(printf '{"pid":%s,"command":"%s","mem_percent":%s}' "$pid_num" "${cmd_name//\"/\\\"}" "$mem_pct")
  done <<< "$hog_rows"

  payload=$(printf '{"timestamp":"%s","status":"%s","exit_code":%d,"cpu_percent":%s,"memory_percent":%s,"load_average":"%s","disks":[%s],"top_processes":[%s]}' \
    "$stamp_utc" "$verdict_label" "$verdict_code" "$cpu_pct" "$ram_pct" "$load_triad" "$mounts_json" "$hogs_json")
  echo "$payload"
  printf '%s\n' "$payload" >> "$log_sink"
else
  {
    echo "=== Health Check @ ${stamp_utc} (${verdict_label}) ==="
    echo "CPU: ${cpu_pct}% | Memory: ${ram_pct}% | Load: ${load_triad}"
    echo "Disks:"
    while IFS=' ' read -r mount_pt used_pct; do
      [[ -n "${mount_pt:-}" ]] || continue
      echo "  ${mount_pt}: ${used_pct}%"
    done <<< "$mount_rows"
    echo "Top 5 Memory Processes:"
    while read -r pid_num cmd_name mem_pct; do
      [[ -n "${pid_num:-}" ]] || continue
      echo "  PID=${pid_num} CMD=${cmd_name} MEM=${mem_pct}%"
    done <<< "$hog_rows"
    echo ""
  } | tee -a "$log_sink"
fi

exit "$verdict_code"
