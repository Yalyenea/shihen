# Executed by sh over stdin. No files, elevated privileges or daemon.
export LC_ALL=C
interval=$1
arch=$(uname -m | tr -cd '[:alnum:]_.-')
kernel=$(uname -r | tr -cd '[:alnum:]_.+-')
case "$(uname -s)" in
Linux)
    boot=$(cat /proc/sys/kernel/random/boot_id)
    drives=""
    ports=""
    for d in /sys/block/*; do
        [ -e "$d/device" ] && drives="$drives ${d##*/}"
    done
    for d in /sys/class/net/*; do
        [ -e "$d/device" ] && ports="$ports ${d##*/}"
    done
    gpu=""
    if command -v nvidia-smi >/dev/null 2>&1; then gpu=nvidia-smi; fi
    delay=0.15
    while :; do
        printf '{"OS":"linux","Info":{"Arch":"%s","Kernel":"Linux %s"},"Boot":"%s",' "$arch" "$kernel" "$boot"
        awk -v drives=" $drives " -v ports=" $ports " '
            $1=="cpu" {busy=$2+$3+$4+$7+$8+$9; idle=$5+$6}
            $1~/^cpu[0-9]+$/ {cores++}
            $1=="MemTotal:" {mem=$2}
            $1=="MemAvailable:" {avail=$2; have=1}
            FILENAME=="/proc/uptime" {t=$1}
            FILENAME=="/proc/loadavg" {load=$1}
            FILENAME=="/proc/diskstats" && index(drives," "$3" ") {rd+=$6; wr+=$10; disk=1}
            FILENAME=="/proc/net/dev" && sub(/:/," ") && index(ports," "$1" ") {rx+=$2; tx+=$10; net=1}
            END {
                printf "\"CPUCores\":%d,\"Busy\":%.0f,\"Idle\":%.0f,\"Clock\":%.2f,\"Load1\":%.2f,",cores,busy,idle,t,load
                if (have) printf "\"MemUsed\":%.0f,\"MemTotal\":%.0f,",(mem-avail)*1024,mem*1024
                if (disk) printf "\"Read\":%.0f,\"Write\":%.0f,",rd*512,wr*512
                if (net) printf "\"Rx\":%.0f,\"Tx\":%.0f,",rx,tx
            }' /proc/stat /proc/meminfo /proc/uptime /proc/loadavg /proc/diskstats /proc/net/dev || exit 1
        if [ -n "$gpu" ]; then
            nvidia-smi --query-gpu=utilization.gpu,memory.used --format=csv,noheader,nounits 2>/dev/null |
                awk -F", " '$1~/^[0-9]+$/ {n++; pct+=$1; if ($2~/^[0-9]+$/) {mem+=$2; m++}}
                    END {if (n) printf "\"GPUPct\":%.2f,",pct/n; if (m) printf "\"GPUMemUsed\":%.0f,",mem*1048576}'
        fi
        df -Pk / | awk 'NR==2 && $2>0 && $4>=0 && $2>=$4 {printf "\"DiskTotal\":%.0f,\"DiskUsed\":%.0f,",$2*1024,($2-$4)*1024}'
        echo '"End":true}' || exit 0
        sleep "$delay"
        delay=$interval
    done
    ;;
Darwin)
    boot=$(sysctl -n kern.bootsessionuuid)
    cores=$(sysctl -n hw.logicalcpu)
    mem=$(sysctl -n hw.memsize)
    # One second to the first live CPU sample even with a long refresh.
    iostat -w 1 -n 0 | while read -r _ _ idle load _; do
        case "$idle" in ''|*[!0-9]*) continue;; esac
        total=$((total + 100 - idle))
        samples=$((samples + 1))
        if [ "$samples" -lt "${target:-1}" ]; then continue; fi
        idle=$((100 - total / samples))
        samples=0 total=0
        if [ -n "$ready" ]; then target=$interval; fi
        ready=1
        printf '{"OS":"darwin","Info":{"Arch":"%s","Kernel":"Darwin %s"},"Boot":"%s","CPUCores":%s,"CPUPct":%d,"Load1":%s,"Clock":%s,' "$arch" "$kernel" "$boot" "$cores" "$((100-idle))" "$load" "$(date +%s)"
        vm_stat | awk -v total="$mem" '
            /page size of/ {size=$8}
            /^Anonymous pages:/ {app=$NF+0}
            /^Pages purgeable:/ {purge=$NF+0}
            /^Pages wired down:/ {wired=$NF+0}
            /^Pages occupied by compressor:/ {compressed=$NF+0}
            END {used=((app>purge?app-purge:0)+wired+compressed)*size
                if (size && used) printf "\"MemTotal\":%.0f,\"MemUsed\":%.0f,",total,(used>total?total:used)}'
        netstat -ibn | awk '$1~/^en[0-9]+$/ && $3~/^<Link/ {rx+=$(NF-4); tx+=$(NF-1); n++}
            END {if (n) printf "\"Rx\":%.0f,\"Tx\":%.0f,",rx,tx}'
        ioreg -r -c IOBlockStorageDriver -d 1 -l -w0 | awk -F, '/"Statistics" =/ {
            for (i=1;i<=NF;i++) {split($i,a,/"Bytes \(Read\)"=/); if (a[2]!="") {rd+=a[2]; n++}
                split($i,a,/"Bytes \(Write\)"=/); if (a[2]!="") wr+=a[2]}}
            END {if (n) printf "\"Read\":%.0f,\"Write\":%.0f,",rd,wr}'
        ioreg -r -c IOAccelerator -d 1 -l -w0 | awk '/"PerformanceStatistics" =/ {
            split($0,a,/"Device Utilization %"=/); if (a[2]!="") printf "\"GPUPct\":%d,",a[2]+0
            split($0,a,/"In use system memory"=/); if (a[2]!="") printf "\"GPUMemUsed\":%.0f,",a[2]+0
            exit}'
        df -Pk /System/Volumes/Data | awk 'NR==2 && $2>0 && $4>=0 && $2>=$4 {printf "\"DiskTotal\":%.0f,\"DiskUsed\":%.0f,",$2*1024,($2-$4)*1024}'
        echo '"End":true}' || exit 0
    done
    ;;
*) exit 64;;
esac
