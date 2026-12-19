package com.nowen.video.v2

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.nowen.video.v2.core.designsystem.NowenTheme
import com.nowen.video.v2.feature.main.NowenPlayerControls
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Synthetic controls test. No personal media, login or watch history is accessed. */
@RunWith(AndroidJUnit4::class)
class PlayerControlsParityTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun seekAudioSubtitlesAndSpeedAreReachableFromControls() {
        val calls = mutableListOf<String>()
        compose.setContent {
            NowenTheme(darkTheme = true, atmosphere = false) {
                NowenPlayerControls(
                    visible = true, title = "测试影片", isPlaying = false, positionMs = 25_000L,
                    bufferedPositionMs = 50_000L, durationMs = 120_000L, seekPreviewMs = null,
                    playbackSpeed = 2.5f, boostingSpeed = null, seekingEnabled = true,
                    onBack = {}, onSettings = {}, onPlayPause = { calls.add("play") },
                    onSeekBy = { calls.add(it.toString()) }, onSeekFractionChange = {}, onSeekFinished = {},
                    onSpeedClick = { calls.add("speed") },
                    hasAudioTracks = true, onAudioClick = { calls.add("audio") },
                    hasSubtitleTracks = true, onSubtitleClick = { calls.add("subtitle") },
                )
            }
        }
        compose.onNodeWithText("测试影片").assertIsDisplayed()
        compose.onNodeWithContentDescription("播放进度").assertIsDisplayed()
        compose.onNodeWithContentDescription("后退 10 秒").performClick()
        compose.onNodeWithContentDescription("前进 10 秒").performClick()
        compose.onNodeWithContentDescription("字幕").performClick()
        compose.onNodeWithContentDescription("音轨").performClick()
        compose.onNodeWithContentDescription("播放速度 2.5×").performClick()
        compose.onNodeWithContentDescription("播放").performClick()
        compose.runOnIdle { assertEquals(listOf("-10000", "10000", "subtitle", "audio", "speed", "play"), calls) }
    }
}
