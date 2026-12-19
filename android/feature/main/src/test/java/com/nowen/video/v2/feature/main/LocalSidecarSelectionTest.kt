package com.nowen.video.v2.feature.main

import com.nowen.video.v2.core.model.SubtitleTrack
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

class LocalSidecarSelectionTest {
    private val original = SubtitleTrack(path = "/media/original.chs.srt")
    private val downloaded = SubtitleTrack(path = "/media/example.cht.subtitlecat.srt")
    private val unsupported = SubtitleTrack(path = "/media/example.sub")

    @Test
    fun downloadedExternalIsRestoredEvenWhenEmbeddedAlsoExists() {
        val tracks = listOf(original, downloaded)
        assertEquals(downloaded, preferredLocalSidecar(tracks, downloaded.sourcePath, hasEmbedded = true))
    }

    @Test
    fun preservesEmbeddedDefaultUnlessAnExternalWasChosen() {
        val tracks = listOf(unsupported, original, downloaded)
        assertFalse(supportsCaptionOverlay(unsupported))
        assertNull(preferredLocalSidecar(tracks, previousPath = "/media/removed.srt", hasEmbedded = true))
        assertEquals(original, preferredLocalSidecar(tracks, previousPath = null, hasEmbedded = false))
    }
}
