# Run only for a detail request. Report executable names and resource counters,
# without argument lists, environment variables or working directories.
export LC_ALL=C
interval=$1
case "$(uname -s)" in
Linux)
    hz=$(getconf CLK_TCK) || exit 1
    page=$(getconf PAGESIZE) || exit 1
    stamp() {
        read -r seconds _ < /proc/uptime || exit 1
        printf '. %s\n' "$seconds"
    }
    reading() {
        awk -v hz="$hz" -v page="$page" 'BEGIN {
            for (i=1;i<ARGC;i++) {
                path=ARGV[i]
                if ((getline line < path)>0) {
                    pid=line+0
                    sub(/^[0-9]+ \(/,"",line)
                    if (match(line,/^.*\) /)) {
                        name=substr(line,1,RLENGTH-2)
                        if (name=="codex-aarch64-u" || name=="codex-x86_64-un") name="codex"
                        split(substr(line,RLENGTH+1),v," ")
                        # Match the local sampler: exclude zombies and PF_KTHREAD.
                        if (v[1]=="Z" || int(v[7]/2097152)%2) { close(path); continue }
                        if (name ~ /^[0-9]+\.[0-9]+\.[0-9]+$/) {
                            cmd="readlink /proc/" pid "/exe 2>/dev/null"
                            if ((cmd | getline exe)>0 && exe ~ /\/claude\/versions\/[0-9]+\.[0-9]+\.[0-9]+( \(deleted\))?$/) name="claude"
                            close(cmd)
                        }
                        if (v[22]>=0 && v[20]>0)
                            printf "%d %d %.0f %.6f %.0f %s\n",pid,v[2],v[22]*page,(v[12]+v[13])/hz,v[20],name
                    }
                }
                close(path)
            }
            exit
        }' /proc/[0-9]*/stat
    }
    ;;
Darwin)
    stamp() {
        /usr/bin/perl -MTime::HiRes=clock_gettime,CLOCK_MONOTONIC -e 'printf ". %.6f\n", clock_gettime(CLOCK_MONOTONIC)'
    }
    reading() {
        # ucomm is limited to 16 bytes. Strip the path locally, before sending.
        ps -wwaxo pid=,ppid=,rss=,time=,lstart=,comm= | awk 'NF>=10 && $1>0 {
            n=split($4,a,":")
            t=a[n]+60*a[n-1]
            if(n==3) t+=3600*a[1]
            month=int((index("JanFebMarAprMayJunJulAugSepOctNovDec",$6)+2)/3)
            split($8,h,":")
            birth=sprintf("%04d%02d%02d%02d%02d%02d",$9,month,$7,h[1],h[2],h[3])
            pid=$1; parent=$2; rss=$3
            for(i=1;i<=9;i++) sub(/^[[:space:]]*[^[:space:]]+[[:space:]]+/,"")
            if ($0 ~ /\/claude\/versions\/[0-9]+\.[0-9]+\.[0-9]+$/) $0="claude"
            sub(/^.*\//,"")
            if(length) printf "%d %d %.0f %.2f %s %s\n",pid,parent,rss*1024,t,birth,$0
        }'
    }
    ;;
*) exit 64;;
esac
delay=1
while :; do
    reading || exit 1
    stamp || exit 1
    sleep "$delay"
    delay=$interval
done
