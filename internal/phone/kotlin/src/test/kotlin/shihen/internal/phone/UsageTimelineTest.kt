package shihen.internal.phone

import java.time.Instant
import java.time.ZoneId
import org.junit.Assert.*
import org.junit.Test

class UsageTimelineTest {
    private val week = UsageTimeline(Instant.parse("2026-03-09T16:00:00Z"), ZoneId.of("America/New_York"))
    private val today = week.days.last()

    @Test fun midnightAndDaylightSaving() {
        val sunday = week.days[5]
        val hour = 3600000L
        week.resume("reader", "page", sunday.start - hour)
        week.pause("reader", "page", today.start + hour)
        week.finish()
        assertEquals(hour, week.days[4].apps["reader"])
        assertEquals(23 * hour, sunday.apps["reader"])
        assertEquals(hour, today.apps["reader"])
    }

    @Test fun overlappingActivitiesAndScreenOff() {
        val start = today.start
        week.resume("reader", "a", start)
        week.resume("reader", "b", start + 2000)
        week.pause("reader", "a", start + 3000)
        week.pause("reader", "a", start + 3500)
        week.stop(start + 5000)
        week.pause("reader", "b", start + 6000)
        week.resume("reader", "c", today.end - 1700)
        week.finish()
        assertEquals(6700L, today.apps["reader"])
    }

    @Test fun lostShutdownDoesNotCountOfflineTime() {
        week.resume("reader", "a", today.start)
        week.restart(today.end - 1000)
        week.finish()
        assertTrue(today.missing)
        assertTrue(today.apps.isEmpty())
    }

    @Test fun lockScreenDoesNotContributeForegroundTime() {
        val start = today.start
        week.resume("reader", "a", start)
        week.display(start + 2000, screenOn = false)
        week.display(start + 2100, keyguard = true)
        week.resume("lock", "a", start + 3000)
        week.pause("lock", "a", start + 8000)
        week.display(start + 9000, screenOn = true)
        week.resume("reader", "a", start + 10000)
        week.display(start + 12000, keyguard = false)
        week.pause("reader", "a", start + 15000)
        week.finish()
        assertEquals(mapOf("reader" to 5000L), today.apps)
    }

    @Test fun historicalBucketsStayInTheirOwnDay() {
        val old = week.days.first()
        week.resume("reader", null, today.start)
        week.stop(today.start + 1000)
        week.finish()
        week.aggregate("reader", today.start, today.end, 5000)
        week.aggregate("reader", old.start, old.end, 6000)
        week.aggregate("reader", old.end - 5000, old.end + 5000, 3000)
        assertEquals(1000L, today.apps["reader"])
        assertEquals(6000L, old.apps["reader"])
        assertTrue(old.partial)
        assertTrue(week.days[1].missing)
        assertTrue(week.days[2].missing)
    }
}
