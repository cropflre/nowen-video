package com.nowen.video.v2.feature.main

import org.junit.Assert.assertEquals
import org.junit.Test

class PlaybackSessionTimelineTest {
    @org.junit.Test
    fun remuxAndManagedSessionsDoNotSeekToTheResumePositionTwice() {
        org.junit.Assert.assertEquals(0L, playerLocalStartMs(90_000L, startsAtSourceOffset = true))
        org.junit.Assert.assertEquals(90_000L, playerLocalStartMs(90_000L, startsAtSourceOffset = false))
        org.junit.Assert.assertEquals(92_000L, absolutePlaybackPositionMs(90_000L, 2_000L))
    }

    @Test
    fun generationRelativePositionMapsToAbsoluteMediaTimeline() {
        assertEquals(
            3_615_000L,
            absolutePlaybackPositionMs(
                sourceOffsetMs = 3_600_000L,
                relativePositionMs = 15_000L,
            ),
        )
    }

    @Test
    fun directPlaybackKeepsOriginalPosition() {
        assertEquals(
            15_000L,
            absolutePlaybackPositionMs(
                sourceOffsetMs = 0L,
                relativePositionMs = 15_000L,
            ),
        )
    }

    @Test
    fun absoluteTargetConvertsBackToGenerationRelativePosition() {
        assertEquals(
            25_000L,
            relativePlaybackPositionMs(
                sourceOffsetMs = 3_600_000L,
                absolutePositionMs = 3_625_000L,
            ),
        )
    }

    @Test
    fun targetsAreClampedToMediaDuration() {
        assertEquals(7_200_000L, clampPlaybackTargetMs(9_000_000L, 7_200_000L))
        assertEquals(0L, clampPlaybackTargetMs(-1_000L, 7_200_000L))
    }
}
