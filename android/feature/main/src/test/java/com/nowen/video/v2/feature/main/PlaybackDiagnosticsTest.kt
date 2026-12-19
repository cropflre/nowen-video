package com.nowen.video.v2.feature.main

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlaybackDiagnosticsTest {
    @Test
    fun `fallback is allowed for io parsing and decoder failures`() {
        assertTrue(shouldAttemptPlaybackFallback(2_001, "direct", "hls", false))
        assertTrue(shouldAttemptPlaybackFallback(3_001, "direct", "hls", false))
        assertTrue(shouldAttemptPlaybackFallback(4_001, "remux", "hls", false))
    }

    @Test
    fun `fallback is attempted only once and requires a distinct url`() {
        assertFalse(shouldAttemptPlaybackFallback(2_001, "direct", "hls", true))
        assertFalse(shouldAttemptPlaybackFallback(2_001, "direct", "", false))
        assertFalse(shouldAttemptPlaybackFallback(2_001, "same", "same", false))
    }

    @Test
    fun `fallback ignores unrelated error groups`() {
        assertFalse(shouldAttemptPlaybackFallback(1_000, "direct", "hls", false))
        assertFalse(shouldAttemptPlaybackFallback(6_001, "direct", "hls", false))
    }

    @Test
    fun `playback methods have stable diagnostic labels`() {
        assertEquals("直接播放", playbackMethodLabel("direct"))
        assertEquals("无损封装转换", playbackMethodLabel("REMUX"))
        assertEquals("视频直通·音频兼容转换", playbackMethodLabel("smart_remux"))
        assertEquals("兼容转码", playbackMethodLabel("transcode"))
        assertEquals("自动选择", playbackMethodLabel("unknown"))
    }
    @Test
    fun directSourceNeverEntersTranscodeFallback() {
        val direct = PlaybackDiagnostics(method = "direct", fallbackMethod = "transcode", fallbackUrl = "https://local/hls")
        assertEquals(DirectSourceRecovery.RetrySameSource, directSourceRecovery(direct, "https://local/stream", 2002, false))
        assertEquals(DirectSourceRecovery.ShowFailure, directSourceRecovery(direct, "https://local/stream", 2002, true))
        assertEquals(DirectSourceRecovery.ShowFailure, directSourceRecovery(direct, "https://local/stream", 4003, false))
        assertEquals(DirectSourceRecovery.ShowFailure, directSourceRecovery(PlaybackDiagnostics(), "https://local/api/stream/a/direct?x=1", 2004, false))
        assertEquals(DirectSourceRecovery.NotDirect, directSourceRecovery(PlaybackDiagnostics(method = "remux"), "https://local/remux", 2002, false))
    }

    @Test
    fun progressAndBufferFractionsStayWithinTrack() {
        assertEquals(0.4f, timelineFraction(400, 1000))
        assertEquals(1f, timelineFraction(1100, 1000))
        assertEquals(0f, timelineFraction(-50, 1000))
        assertEquals(0f, timelineFraction(10, 0))
    }
}
