package com.nowen.video.v2.feature.main

import com.nowen.video.v2.core.model.OnlineSubtitleResult
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AutoSubtitleMatchTest {
    private fun candidate(id: String, language: String, score: Int, confirmed: Boolean, source: String = "subtitlecat") =
        OnlineSubtitleResult(id = id, language = language, matchScore = score, autoEligible = confirmed, source = source)

    @Test
    fun rejectsTitleOnlyAndUnknownSourcesEvenIfTheirScoresAreHigh() {
        assertNull(chooseAutoSubtitle(listOf(
            candidate("wrong-episode", "zh-CN", 100, false),
            candidate("other-source", "zh-CN", 100, true, "other"),
            candidate("unrequested-language", "ja", 100, true),
        )))
    }

    @Test
    fun picksHighestConfirmedScoreInPreferredLanguageThenFallsBackToTraditional() {
        val traditional = candidate("traditional", "zh-TW", 100, true)
        val strong = candidate("strong", "zh-cn", 90, true)
        val weak = candidate("weak", "zh-CN", 70, true)
        assertEquals("strong", chooseAutoSubtitle(listOf(traditional, strong, weak))?.id)
        assertEquals("traditional", chooseAutoSubtitle(listOf(traditional, weak.copy(autoEligible = false)))?.id)
    }
}
