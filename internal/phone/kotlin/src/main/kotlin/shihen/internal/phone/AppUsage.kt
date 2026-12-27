package shihen.internal.phone

import android.app.Activity
import android.app.AppOpsManager
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Process
import android.provider.Settings
import java.time.Instant
import java.time.ZoneId
import kotlin.coroutines.coroutineContext
import kotlinx.coroutines.ensureActive
import org.json.JSONArray
import org.json.JSONObject

// This query belongs to the Apps tab only. It never enters the live sample.
internal object AppUsage {
    fun openSettings(activity: Activity) {
        val action = Settings.ACTION_USAGE_ACCESS_SETTINGS
        try {
            activity.startActivity(Intent(action, Uri.fromParts("package", activity.packageName, null)))
            return
        } catch (e: RuntimeException) {
            if (e !is ActivityNotFoundException && e !is SecurityException) throw e
        }
        activity.startActivity(Intent(action))
    }

    suspend fun read(context: Context): JSONObject {
        val ops = context.getSystemService(AppOpsManager::class.java)
        val allowed = ops.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS,
            Process.myUid(), context.packageName) == AppOpsManager.MODE_ALLOWED
        val result = JSONObject().put("Granted", allowed)
        if (!allowed) return result

        val stats = context.getSystemService(UsageStatsManager::class.java)
        val week = UsageTimeline(Instant.now(), ZoneId.systemDefault())
        val event = Event()
        var start = week.lookback
        for (end in listOf(week.days.first().start) + week.days.map { it.end }) {
            coroutineContext.ensureActive()
            if (end <= start) continue
            val events = checkNotNull(stats.queryEvents(start, end))
            while (events.getNextEvent(event)) {
                val at = event.timeStamp
                if (at < start || at >= end) continue
                when (event.eventType) {
                    Event.ACTIVITY_RESUMED -> week.resume(event.packageName, event.className, at)
                    Event.ACTIVITY_PAUSED, Event.ACTIVITY_STOPPED -> week.pause(event.packageName, event.className, at)
                    Event.SCREEN_NON_INTERACTIVE -> week.display(at, screenOn = false)
                    Event.SCREEN_INTERACTIVE -> week.display(at, screenOn = true)
                    Event.KEYGUARD_SHOWN -> week.display(at, keyguard = true)
                    Event.KEYGUARD_HIDDEN -> week.display(at, keyguard = false)
                    Event.DEVICE_SHUTDOWN -> week.stop(at)
                    Event.DEVICE_STARTUP -> week.restart(at)
                }
            }
            start = end
        }
        week.finish()
        if (week.days.any { !it.events }) {
            val rows = stats.queryUsageStats(UsageStatsManager.INTERVAL_DAILY,
                week.days.first().start, week.days.last().end)
            for (row in rows.orEmpty()) {
                val end = if (row.lastTimeUsed in (row.firstTimeStamp + row.totalTimeInForeground)..row.lastTimeStamp)
                    row.lastTimeUsed else row.lastTimeStamp
                week.aggregate(row.packageName, row.firstTimeStamp, end, row.totalTimeInForeground)
            }
        }

        val pm = context.packageManager
        val names = mutableMapOf<String, String>()
        val days = JSONArray()
        for (day in week.days) {
            coroutineContext.ensureActive()
            val apps = JSONArray()
            for ((id, ms) in day.apps.entries.sortedByDescending { it.value }) {
                val name = names.getOrPut(id) {
                    try { pm.getApplicationInfo(id, 0).loadLabel(pm).toString() }
                    catch (_: PackageManager.NameNotFoundException) { id }
                }
                apps.put(JSONObject().put("Name", name).put("ActiveMS", ms))
            }
            val date = day.date
            days.put(JSONObject().put("Date", "${date.monthValue}/${date.dayOfMonth}")
                .put("ActiveMS", day.apps.values.sum()).put("Apps", apps)
                .put("Partial", day.partial).put("Missing", day.missing))
        }
        return result.put("Days", days)
    }
}
