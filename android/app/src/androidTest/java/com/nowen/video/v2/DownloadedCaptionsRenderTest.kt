package com.nowen.video.v2

import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.View
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.SubtitleView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.nowen.video.v2.core.model.SubtitleTrack
import com.nowen.video.v2.feature.main.parseDownloadedCaptions
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
@androidx.annotation.OptIn(UnstableApi::class)
class DownloadedCaptionsRenderTest {
    @Test
    fun downloadedSrtActuallyRendersAtAbsoluteMovieTimeEvenAfterSeeking() {
        val srt = """
            1
            00:01:31,250 --> 00:01:33,000
            新下载的字幕

            2
            00:01:35,000 --> 00:01:37,000
            第二句

        """.trimIndent()
        val track = parseDownloadedCaptions(SubtitleTrack(title = "fixture", format = "srt"), srt.encodeToByteArray())
        assertTrue(track.cuesAt(91_249).isEmpty())
        assertEquals("第二句", track.cuesAt(96_000).single().text.toString())
        assertTrue(track.cuesAt(94_000).isEmpty())
        val firstCue = track.cuesAt(90_000 + 2_000)
        assertEquals("新下载的字幕", firstCue.single().text.toString())
        assertTrue(track.cuesAt(93_000).isEmpty())
        assertTrue(track.cuesAt(92_000, delayMs = 1_000).isEmpty())
        assertEquals("新下载的字幕", track.cuesAt(92_300, delayMs = 1_000).single().text.toString())
        assertEquals("新下载的字幕", track.cuesAt(90_500, delayMs = -1_000).single().text.toString())


        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.runOnMainSync {
            val view = SubtitleView(instrumentation.targetContext)
            val width = 720
            val height = 400
            view.measure(View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY), View.MeasureSpec.makeMeasureSpec(height, View.MeasureSpec.EXACTLY))
            view.layout(0, 0, width, height)
            val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(bitmap)
            val pixels = IntArray(width * height)
            view.setCues(firstCue)
            view.draw(canvas)
            bitmap.getPixels(pixels, 0, width, 0, 0, width, height)
            assertTrue("subtitle should actually paint in the Android renderer", pixels.any { it != 0 })
            bitmap.eraseColor(0)
            view.setCues(emptyList())
            view.draw(canvas)
            bitmap.getPixels(pixels, 0, width, 0, 0, width, height)
            assertFalse("no cue should leave the subtitle layer transparent", pixels.any { it != 0 })
            bitmap.recycle()
        }
    }

    @Test(expected = IllegalArgumentException::class)
    fun unplayableSubtitleIsNotReportedAsLoaded() {
        parseDownloadedCaptions(SubtitleTrack(format = "srt"), "<html>invalid response</html>".encodeToByteArray())
    }
}
