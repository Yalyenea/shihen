package shihen.internal.phone

import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

// Android's daily buckets need not start at midnight. Keep sessions open
// across queries and clip each completed session to actual local midnights.
internal class UsageTimeline(now: Instant, zone: ZoneId) {
    class Day(val date: LocalDate, val start: Long, val end: Long) {
        val apps = mutableMapOf<String, Long>()
        var events = false
        var partial = false
        var observed = false
        val missing get() = !observed || partial && apps.isEmpty()

        fun add(id: String, duration: Long) {
            apps[id] = (apps[id] ?: 0) + duration
            observed = true
        }
    }

    private val first = now.atZone(zone).toLocalDate().minusDays(6)
    val lookback = first.minusDays(1).atStartOfDay(zone).toInstant().toEpochMilli()
    val days = (0L..6L).map {
        val date = first.plusDays(it)
        Day(date, date.atStartOfDay(zone).toInstant().toEpochMilli(),
            minOf(now, date.plusDays(1).atStartOfDay(zone).toInstant()).toEpochMilli())
    }
    private class Session(var start: Long) {
        val activities = mutableSetOf<String?>()
    }

    private val active = mutableMapOf<String, Session>()
    private var firstEvent = Long.MAX_VALUE
    private var interactive = true
    private var locked = false
    private val visible get() = interactive && !locked

    fun resume(id: String, activity: String?, at: Long) {
        mark(at)
        active.getOrPut(id) { Session(at) }.activities.add(activity)
    }

    fun pause(id: String, activity: String?, at: Long) {
        mark(at)
        val session = active[id] ?: return
        if (activity != null && (!session.activities.remove(activity) || session.activities.isNotEmpty())) return
        close(id, session.start, at)
        active.remove(id)
    }

    fun stop(at: Long) {
        mark(at)
        for ((id, session) in active) close(id, session.start, at)
        active.clear()
    }

    // Some devices resume activities behind the keyguard before unlocking.
    fun display(at: Long, screenOn: Boolean = interactive, keyguard: Boolean = locked) {
        val wasVisible = visible
        if (wasVisible && (!screenOn || keyguard)) stop(at)
        interactive = screenOn
        locked = keyguard
        if (!wasVisible && visible) {
            for (session in active.values) session.start = at
        }
    }

    // A restart without a shutdown event has no reliable closing timestamp.
    fun restart(at: Long) {
        mark(at)
        for (session in active.values) {
            for (day in days) if (session.start < day.end && at > day.start) day.partial = true
        }
        active.clear()
        interactive = true
        locked = false
    }

    fun finish() {
        for ((id, session) in active) close(id, session.start, days.last().end)
        active.clear()
        days.find { firstEvent > it.start && firstEvent < it.end }?.partial = true
    }

    private fun mark(at: Long) {
        firstEvent = minOf(firstEvent, at)
        days.find { at >= it.start && at < it.end }?.let {
            it.events = true
            it.observed = true
        }
    }

    private fun close(id: String, start: Long, end: Long) {
        if (!visible) return
        for (day in days) {
            val ms = minOf(day.end, end) - maxOf(day.start, start)
            if (ms > 0) {
                day.events = true
                day.add(id, ms)
            }
        }
    }

    // Android keeps event history for only a few days. On older days use
    // aggregates only when the whole usage interval belongs to that day.
    fun aggregate(id: String, start: Long, end: Long, duration: Long) {
        if (end <= start || duration <= 0) return
        for (day in days) {
            if (day.events || end <= day.start || start >= day.end) continue
            if (start >= day.start && end <= day.end && duration <= end - start) {
                day.add(id, duration)
            } else {
                day.partial = true
            }
        }
    }
}
