# Single-process sampler for hosts with system Python 3. Runs over SSH stdin
# in isolated mode, without site packages, bytecode writes or subprocesses.
import ctypes as c
import json
import os
import select
import sys
import time

interval = int(sys.argv[1])
sensors = json.loads(sys.argv[2])
want_temp = sys.argv[3] == "1"
clock = time.monotonic
system = os.uname()
info = dict(Kernel=system.sysname + " " + system.release, Arch=system.machine,
            Shell=os.path.basename(os.getenv("SHELL", "")))
point = dict(OS=sys.platform, CPUCores=os.cpu_count(), End=True, Info=info, TempControl=True)


def record_temp(kind, value):
    if 0 < value < 130:
        name = kind + "Temp"
        info[name] = max(info.get(name, 0), value)


def field(path, prefix=""):
    try:
        with open(path, errors="replace") as src:
            for line in src:
                if line.startswith(prefix):
                    return " ".join(line[len(prefix):].strip().strip('"').split())[:60]
    except OSError:
        pass
    return ""


def disk_space(root):
    try:
        fs = os.statvfs(root)
    except OSError:
        return
    total = fs.f_blocks * fs.f_frsize
    used = (fs.f_blocks - fs.f_bavail) * fs.f_frsize
    if total > 0 and 0 <= used <= total:
        point.update(DiskTotal=total, DiskUsed=used)


if sys.platform == "linux":
    with open("/proc/sys/kernel/random/boot_id") as src:
        point["Boot"] = src.read().strip()

    info.update(System=field("/etc/os-release", "PRETTY_NAME="),
                Model=field("/sys/class/dmi/id/product_name"),
                CPU=field("/proc/cpuinfo", "model name").lstrip(": "),
                Desktop=os.getenv("XDG_CURRENT_DESKTOP", ""))
    boot_time = field("/proc/stat", "btime ")
    if boot_time.isdecimal():
        info["BootTime"] = int(boot_time)

    def physical(directory):
        try:
            names = os.listdir(directory)
        except OSError:
            return set()
        return {name for name in names
                if os.path.exists(directory + "/" + name + "/device")}

    drives = physical("/sys/block")
    ports = physical("/sys/class/net")
    def sensor_inputs():
        import glob
        inputs = []
        for directory in glob.glob("/sys/class/hwmon/hwmon*"):
            kind = sensors["hwmon"].get(field(directory + "/name"))
            if kind:
                pattern = "temp1_input" if kind == "GPU" else "temp*_input"
                inputs.extend((kind, path) for path in glob.glob(directory + "/" + pattern))
        return inputs

    inputs = None
    def temperatures():
        global inputs
        if inputs is None:
            inputs = sensor_inputs()
        for kind, path in inputs:
            raw = field(path)
            if raw.isdecimal():
                record_temp(kind, int(raw)/1000)

    gpus = []
    if os.path.exists("/dev/nvidiactl"):
        try:
            nv = c.CDLL("libnvidia-ml.so.1")
        except OSError:
            nv = None
        if nv and nv.nvmlInit_v2() == 0:
            count = c.c_uint()
            nv.nvmlDeviceGetCount_v2(c.byref(count))
            for i in range(count.value):
                handle = c.c_void_p()
                if nv.nvmlDeviceGetHandleByIndex_v2(i, c.byref(handle)) == 0:
                    gpus.append(handle)

    if gpus and hasattr(nv, "nvmlDeviceGetName"):
        name = c.create_string_buffer(96)
        cards = []
        for handle in gpus:
            if nv.nvmlDeviceGetName(handle, name, len(name)) == 0:
                cards.append(name.value.decode(errors="replace"))
        info["GPU"] = " · ".join(cards)[:60]

    def sample():
        with open("/proc/stat") as src:
            ticks = list(map(int, src.readline().split()[1:9]))
        idle = ticks[3] + ticks[4]
        point.update(Busy=sum(ticks) - idle, Idle=idle)
        with open("/proc/meminfo") as src:
            for line in src:
                if line.startswith("MemTotal:"):
                    total = int(line.split()[1]) * 1024
                if line.startswith("MemAvailable:"):
                    point.update(MemTotal=total, MemUsed=total-int(line.split()[1])*1024)
                    break
        with open("/proc/diskstats") as src:
            disks = [r for r in map(str.split, src) if r[2] in drives]
        if disks:
            point.update(Read=sum(int(r[5]) for r in disks)*512,
                         Write=sum(int(r[9]) for r in disks)*512)
        with open("/proc/net/dev") as src:
            net = []
            for line in src:
                if ":" not in line:
                    continue
                name, rest = line.split(":", 1)
                if name.strip() in ports:
                    fields = rest.split()
                    if len(fields) >= 9:
                        net.append((int(fields[0]), int(fields[8])))
        if net:
            point.update(Rx=sum(rx for rx, _ in net), Tx=sum(tx for _, tx in net))
        usage, memory = [], []
        for gpu in gpus:
            rates = (c.c_uint * 2)()
            if nv.nvmlDeviceGetUtilizationRates(gpu, c.byref(rates)) == 0:
                usage.append(rates[0])
            if hasattr(nv, "nvmlDeviceGetMemoryInfo_v2"):
                # nvmlMemory_v2_t: version, total, reserved, free, used.
                mem = (c.c_uint64 * 5)()
                mem[0] = c.sizeof(mem) | (2 << 24)
                if nv.nvmlDeviceGetMemoryInfo_v2(gpu, c.byref(mem)) == 0:
                    memory.append(mem[4])
        point.update(GPUPct=sum(usage)/len(usage) if usage else None,
                     GPUMemUsed=sum(memory) if memory else None)
        disk_space("/")

elif sys.platform == "darwin":
    import struct

    lib = c.CDLL(None)
    io = c.CDLL("/System/Library/Frameworks/IOKit.framework/IOKit")
    cf = c.CDLL("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
    ptr, uint, ref = c.c_void_p, c.c_uint, c.byref
    host = lib.mach_host_self()
    pagesize = os.sysconf("SC_PAGE_SIZE")
    total = os.sysconf("SC_PHYS_PAGES") * pagesize
    boot = c.create_string_buffer(64)
    lib.sysctlbyname(b"kern.bootsessionuuid", boot, ref(c.c_size_t(len(boot))), None, 0)
    point.update(Boot=boot.value.decode(), MemTotal=total)
    def sysctl(name):
        buf = c.create_string_buffer(256)
        if lib.sysctlbyname(name, buf, ref(c.c_size_t(len(buf))), None, 0) == 0:
            return buf.value.decode(errors="replace")
        return ""

    info.update(System="macOS " + sysctl(b"kern.osproductversion"),
                Model=sysctl(b"hw.model"), CPU=sysctl(b"machdep.cpu.brand_string"))
    boot_time = (c.c_long * 2)()
    if lib.sysctlbyname(b"kern.boottime", boot_time, ref(c.c_size_t(c.sizeof(boot_time))), None, 0) == 0:
        info["BootTime"] = boot_time[0]
    io.IOServiceMatching.restype = ptr
    sensor_keys = {}
    if sensors:
        brand = info["CPU"]
        for model, keys in sensors["apple"].items():
            base = brand == model
            if base or brand.startswith(model + " ") or (model == "Intel" and model in brand):
                sensor_keys = dict(CPU=keys["CPU"], Memory=keys["Memory"] if base else "",
                                   GPU=keys["GPU"] + " " + keys["BaseGPU" if base else "OtherGPU"])
                break

    # Same read-only SMCKeyData_t layout and commands as temperature_darwin.go.
    def smc_read(conn, key):
        request, result = (c.c_ubyte * 80)(), (c.c_ubyte * 80)()
        struct.pack_into("=I", request, 0, int.from_bytes(key.encode(), "big"))
        def read(cmd):
            size = c.c_size_t(80)
            request[42] = cmd
            return (io.IOConnectCallStructMethod(conn, 2, request, 80, result, ref(size)) == 0
                    and size.value == 80 and result[40] == 0)
        if not read(9):
            return 0
        request[28:32] = result[28:32]
        fmt = bytes(result[32:36])[::-1]
        if read(5):
            if fmt == b"flt ":
                return struct.unpack_from("=f", result, 48)[0]
            if fmt == b"sp78":
                return struct.unpack_from(">h", result, 48)[0]/256
        return 0

    def temperatures():
        if not sensor_keys:
            return
        service = io.IOServiceGetMatchingService(0, ptr(io.IOServiceMatching(b"AppleSMC")))
        if not service:
            return
        conn = uint()
        status = io.IOServiceOpen(service, lib.mach_task_self(), 0, ref(conn))
        io.IOObjectRelease(service)
        if status == 0:
            try:
                for kind, names in sensor_keys.items():
                    for name in names.split():
                        record_temp(kind, smc_read(conn, name))
            finally:
                io.IOServiceClose(conn)

    io.IORegistryEntryCreateCFProperty.restype = ptr
    cf.CFStringCreateWithCString.restype = ptr
    cf.CFDictionaryGetValue.restype = ptr
    cf_keys = {}

    def cf_key(name):
        if name not in cf_keys:
            cf_keys[name] = ptr(cf.CFStringCreateWithCString(None, name, 0x08000100))
        return cf_keys[name]

    def stats(service, group, fields):
        it = uint()
        match = ptr(io.IOServiceMatching(service))
        values = {k: [] for k in fields}
        if io.IOServiceGetMatchingServices(0, match, ref(it)) == 0:
            while True:
                entry = io.IOIteratorNext(it)
                if not entry:
                    break
                props = ptr(io.IORegistryEntryCreateCFProperty(entry, cf_key(group), None, 0))
                io.IOObjectRelease(entry)
                if not props:
                    continue
                if cf.CFGetTypeID(props) == cf.CFDictionaryGetTypeID():
                    for k in fields:
                        v = ptr(cf.CFDictionaryGetValue(props, cf_key(k)))
                        n = c.c_int64()
                        if v and cf.CFGetTypeID(v) == cf.CFNumberGetTypeID() and cf.CFNumberGetValue(v, 4, ref(n)):
                            values[k].append(n.value)
                cf.CFRelease(props)
            io.IOObjectRelease(it)
        for k, (name, combine) in fields.items():
            point[name] = combine(values[k]) if values[k] else None

    # NET_RT_IFLIST2 returns if_msghdr2 (160 bytes) then sockaddr_dl.
    mib = (c.c_int * 6)(4, 17, 0, 0, 6, 0)
    def network():
        size = c.c_size_t()
        if lib.sysctl(mib, 6, None, ref(size), None, 0) or not 0 < size.value < 1<<24:
            return
        buf = c.create_string_buffer(size.value)
        if lib.sysctl(mib, 6, buf, ref(size), None, 0):
            return
        i, interfaces = 0, []
        while i+4 <= size.value:
            length, version, kind = struct.unpack_from("=HBB", buf, i)
            if length < 4 or i+length > size.value:
                break
            if kind == 18 and length >= 171 and buf[i+32] == b"\x06" and buf[i+8][0] & 1:
                name = buf[i+168:i+168+buf[i+165][0]]
                if name.startswith(b"en") and name[2:].isdigit():
                    interfaces.append(struct.unpack_from("=QQ", buf, i+96))
            i += length
        if interfaces:
            point.update(Rx=sum(x for x,y in interfaces), Tx=sum(y for x,y in interfaces))

    def sample():
        cpu = (uint * 4)()
        if lib.host_statistics64(host, 3, cpu, ref(uint(4))) == 0:
            point.update(Busy=cpu[0]+cpu[1]+cpu[3], Idle=cpu[2])
        # vm_statistics64 rev 1, in 32-bit words. Same accounting as Shihen.
        vm = (uint * 38)()
        if lib.host_statistics64(host, 4, vm, ref(uint(38))) == 0:
            point["MemUsed"] = min(total, pagesize*(max(0, vm[35]-vm[22])+vm[3]+vm[32]))
        stats(b"IOBlockStorageDriver", b"Statistics", {
            b"Bytes (Read)": ("Read", sum), b"Bytes (Write)": ("Write", sum)})
        stats(b"IOAccelerator", b"PerformanceStatistics", {
            b"Device Utilization %": ("GPUPct", max), b"In use system memory": ("GPUMemUsed", sum)})
        network()
        disk_space("/System/Volumes/Data")
else:
    sys.exit(64)

for key, text in info.items():
    if isinstance(text, str):
        clean = "".join(ch if ch.isprintable() else " " for ch in text)
        info[key] = clean.encode("utf-8")[:256].decode("utf-8", "ignore").strip()

defaults = point.copy()
delay = .15
next_temp = 0
while True:
    point = defaults.copy()
    start = clock()
    sample()
    if select.select([3], [], [], 0)[0]:
        change = os.read(3, 4096)
        if not change:
            break
        want_temp = change[-1:] == b"1"
        next_temp = 0
    if start >= next_temp:
        for kind in ("CPU", "GPU", "Memory"):
            info.pop(kind + "Temp", None)
        if want_temp:
            temperatures()
        next_temp = start + 5
    point.update(Clock=start, Load1=round(os.getloadavg()[0], 2))
    print(json.dumps(point, separators=(",", ":")), flush=True)
    time.sleep(max(0, delay-(clock()-start)))
    delay = interval
