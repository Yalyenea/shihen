package shihen.internal.phone

import android.app.ActivityManager
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.TrafficStats
import android.os.BatteryManager
import android.os.Build
import android.os.StatFs
import android.os.SystemClock
import android.system.Os
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.util.Locale
import android.opengl.EGL14
import android.opengl.GLES20
import java.net.NetworkInterface
import java.net.SocketException
import dev.mygo.Native
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

fun makeSensor(): Sensor = Device()

private class Device : Sensor {
    private val context get() = Native.context

    private val policies by lazy {
        File("/sys/devices/system/cpu/cpufreq").listFiles().orEmpty()
            .filter { it.name.startsWith("policy") }
            .sortedBy { it.name.removePrefix("policy").toIntOrNull() }
            .map { File(it, "scaling_cur_freq") }
    }
    private val gpu by lazy { renderer() }

    override suspend fun usage() = AppUsage.read(context).toString()

    override suspend fun openUsageSettings() = withContext(Dispatchers.Main) {
        AppUsage.openSettings(checkNotNull(Native.activity))
    }

    override suspend fun sample(): String {
        val memory = ActivityManager.MemoryInfo()
        context.getSystemService(ActivityManager::class.java).getMemoryInfo(memory)
        val disk = StatFs(context.filesDir.path)
        val network = context.getSystemService(ConnectivityManager::class.java)
        val active = network.activeNetwork
        val caps = network.getNetworkCapabilities(active)
        val link = network.getLinkProperties(active)
        val transport = listOf(
            NetworkCapabilities.TRANSPORT_WIFI to "Wi-Fi",
            NetworkCapabilities.TRANSPORT_CELLULAR to "Cellular",
            NetworkCapabilities.TRANSPORT_ETHERNET to "Ethernet",
            NetworkCapabilities.TRANSPORT_VPN to "VPN"
        ).filter { caps?.hasTransport(it.first) == true }.joinToString(" · ") { it.second }

        val info = JSONObject()
            .put("System", "Android ${Build.VERSION.RELEASE} · API ${Build.VERSION.SDK_INT}")
            .put("Model", "${Build.MANUFACTURER} ${Build.MODEL}")
            .put("Arch", Build.SUPPORTED_ABIS.firstOrNull())
            .put("Kernel", "Linux ${Os.uname().release}")
            .put("BootTime", (System.currentTimeMillis() - SystemClock.elapsedRealtime()) / 1000)
            .put("Network", transport)
            .put("Locale", context.resources.configuration.locales[0].toLanguageTag())
        if (Build.VERSION.SDK_INT >= 31 && Build.SOC_MODEL != Build.UNKNOWN) {
            info.put("CPU", "${Build.SOC_MANUFACTURER} ${Build.SOC_MODEL}".trim())
        }
        info.put("GPU", gpu)
        val speeds = policies.mapNotNull { file ->
            try { file.readText().trim().toLongOrNull()?.takeIf { it > 0 } }
            catch (_: IOException) { null }
            catch (_: SecurityException) { null }
        }
        if (speeds.isNotEmpty()) {
            info.put("CPUFrequency", speeds.joinToString(" / ") { String.format(Locale.ROOT, "%.2f", it / 1e6) } + " GHz")
        }
        val metrics = context.resources.displayMetrics
        info.put("Display", "${metrics.widthPixels} × ${metrics.heightPixels}")
        val battery = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        if (battery != null) {
            val level = battery.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
            val scale = battery.getIntExtra(BatteryManager.EXTRA_SCALE, -1)
            if (scale > 0 && level in 0..scale) info.put("Battery", 100.0 * level / scale)
            if (battery.hasExtra(BatteryManager.EXTRA_TEMPERATURE)) {
                info.put("BatteryTemp", battery.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0) / 10.0)
            }
            info.put("Charging", battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1) == BatteryManager.BATTERY_STATUS_CHARGING)
        }
        return JSONObject()
            .put("Info", info)
            .put("Cores", Runtime.getRuntime().availableProcessors())
            .put("MemTotal", memory.totalMem)
            .put("MemUsed", memory.totalMem - memory.availMem)
            .put("DiskTotal", disk.totalBytes)
            .put("DiskUsed", disk.totalBytes - disk.availableBytes)
            .put("Rx", TrafficStats.getTotalRxBytes())
            .put("Tx", TrafficStats.getTotalTxBytes())
            .put("Network", JSONObject().put("Addresses", addresses())
                .put("Gateway", link?.routes?.filter { it.isDefaultRoute }
                    ?.mapNotNull { it.gateway?.takeUnless { ip -> ip.isAnyLocalAddress }?.hostAddress }
                    ?.distinct()?.joinToString(", "))
                .put("DNS", link?.dnsServers?.mapNotNull { it.hostAddress }?.joinToString(", ")))
            .toString()
    }

    // Only this phone sees the complete address list. Android restricts native
    // access to the routing table, so enumerate through the Android API.
    private fun addresses(): JSONArray {
        val result = JSONArray()
        try {
            val interfaces = NetworkInterface.getNetworkInterfaces() ?: return result
            for (iface in interfaces) {
                if (!iface.isUp || iface.isLoopback) continue
                for (address in iface.interfaceAddresses) {
                    val ip = address.address ?: continue
                    if (ip.isLinkLocalAddress || ip.isLoopbackAddress || ip.isMulticastAddress) continue
                    val name = when {
                        iface.name.startsWith("wlan") -> "Wi-Fi"
                        iface.name.startsWith("tun") -> "VPN"
                        else -> iface.name
                    }
                    result.put(JSONObject().put("IP", ip.hostAddress?.substringBefore('%')).put("Name", name)
                        .put("Prefix", address.networkPrefixLength.toInt()))
                }
            }
        } catch (_: SocketException) {
            return JSONArray()
        } catch (_: SecurityException) {
            return JSONArray()
        }
        return result
    }

    // Use a private offscreen context on a worker, never the UI renderer’s context.
    private fun renderer(): String? {
        val display = EGL14.eglGetDisplay(EGL14.EGL_DEFAULT_DISPLAY)
        if (display == EGL14.EGL_NO_DISPLAY || !EGL14.eglInitialize(display, null, 0, null, 0)) return null
        var surface = EGL14.EGL_NO_SURFACE
        var ctx = EGL14.EGL_NO_CONTEXT
        try {
            val attributes = intArrayOf(EGL14.EGL_SURFACE_TYPE, EGL14.EGL_PBUFFER_BIT,
                EGL14.EGL_RENDERABLE_TYPE, EGL14.EGL_OPENGL_ES2_BIT, EGL14.EGL_NONE)
            val configs = arrayOfNulls<android.opengl.EGLConfig>(1)
            if (!EGL14.eglChooseConfig(display, attributes, 0, configs, 0, 1, IntArray(1), 0)) return null
            val config = configs[0] ?: return null
            ctx = EGL14.eglCreateContext(display, config, EGL14.EGL_NO_CONTEXT,
                intArrayOf(EGL14.EGL_CONTEXT_CLIENT_VERSION, 2, EGL14.EGL_NONE), 0)
            if (ctx == EGL14.EGL_NO_CONTEXT) return null
            surface = EGL14.eglCreatePbufferSurface(display, config,
                intArrayOf(EGL14.EGL_WIDTH, 1, EGL14.EGL_HEIGHT, 1, EGL14.EGL_NONE), 0)
            if (surface == EGL14.EGL_NO_SURFACE || !EGL14.eglMakeCurrent(display, surface, surface, ctx)) return null
            return GLES20.glGetString(GLES20.GL_RENDERER)
        } finally {
            EGL14.eglMakeCurrent(display, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_CONTEXT)
            if (surface != EGL14.EGL_NO_SURFACE) EGL14.eglDestroySurface(display, surface)
            if (ctx != EGL14.EGL_NO_CONTEXT) EGL14.eglDestroyContext(display, ctx)
            // The default display is shared with MyGo's renderer.
            EGL14.eglReleaseThread()
        }
    }
}
