package com.nowen.video.v2.feature.main

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.extractor.text.CuesWithTiming
import androidx.media3.extractor.text.DefaultSubtitleParserFactory
import androidx.media3.extractor.text.SubtitleParser
import androidx.media3.ui.SubtitleView
import com.nowen.video.v2.core.model.SubtitleTrack
import kotlinx.coroutines.delay

internal class DownloadedSubtitleLoadException(cause: Throwable) : Exception(cause)

class DownloadedCaptionTrack internal constructor(
    val track: SubtitleTrack,
    private val timeline: List<CaptionSlice>,
) {
    // Prefix maxima let a seek find active overlapping cues without replaying the previous timeline.
    private val maxEndThrough = LongArray(timeline.size).also { ends ->
        var end = Long.MIN_VALUE
        timeline.forEachIndexed { index, slice ->
            end = maxOf(end, slice.endUs)
            ends[index] = end
        }
    }

    fun cuesAt(positionMs: Long, delayMs: Int = 0): List<Cue> {
        val adjusted = positionMs.coerceIn(0L, Long.MAX_VALUE / 1000L) - delayMs
        if (adjusted < 0L) return emptyList()
        val now = adjusted.coerceAtMost(Long.MAX_VALUE / 1000L) * 1000L
        var lo = 0
        var hi = timeline.size
        while (lo < hi) {
            val mid = (lo + hi) ushr 1
            if (timeline[mid].startUs <= now) lo = mid + 1 else hi = mid
        }
        val active = mutableListOf<CaptionSlice>()
        var index = lo - 1
        while (index >= 0 && maxEndThrough[index] > now) {
            val slice = timeline[index--]
            if (slice.endUs > now) active.add(slice)
        }
        return active.asReversed().flatMap { it.cues }
    }
}

internal data class CaptionSlice(val startUs: Long, val endUs: Long, val cues: List<Cue>)

internal fun supportsCaptionOverlay(track: SubtitleTrack): Boolean =
    track.sourcePath.isNotBlank() && track.format.ifBlank { track.sourcePath.substringAfterLast('.') }.lowercase() in
        setOf("srt", "subrip", "ass", "ssa", "vtt", "webvtt", "ttml", "xml")

internal fun preferredLocalSidecar(tracks: List<SubtitleTrack>, previousPath: String?, hasEmbedded: Boolean): SubtitleTrack? {
    val supported = tracks.filter(::supportsCaptionOverlay)
    return supported.firstOrNull { it.sourcePath == previousPath } ?: supported.firstOrNull().takeUnless { hasEmbedded }
}

@androidx.annotation.OptIn(UnstableApi::class)
fun parseDownloadedCaptions(track: SubtitleTrack, bytes: ByteArray): DownloadedCaptionTrack {
    val format = Format.Builder().setSampleMimeType(subtitleMimeType(track.format, track.sourcePath)).build()
    val parser = DefaultSubtitleParserFactory().create(format)
    val samples = mutableListOf<CuesWithTiming>()
    parser.parse(bytes, SubtitleParser.OutputOptions.allCues()) { sample -> samples.add(sample) }
    val ordered = samples.sortedBy { it.startTimeUs }
    val timeline = ordered.mapIndexedNotNull { index, sample ->
        if (sample.startTimeUs == C.TIME_UNSET || sample.cues.isEmpty()) return@mapIndexedNotNull null
        val end = if (sample.endTimeUs == C.TIME_UNSET) ordered.getOrNull(index + 1)?.startTimeUs ?: Long.MAX_VALUE
        else sample.endTimeUs
        if (end <= sample.startTimeUs) return@mapIndexedNotNull null
        CaptionSlice(sample.startTimeUs, end, sample.cues)
    }
    require(timeline.isNotEmpty()) { "字幕没有可显示的时间轴" }
    return DownloadedCaptionTrack(track, timeline)
}

@androidx.annotation.OptIn(UnstableApi::class)
@Composable
internal fun DownloadedCaptionOverlay(
    track: DownloadedCaptionTrack, positionMs: () -> Long, delayMs: Int, modifier: Modifier = Modifier,
) {
    val currentPosition by rememberUpdatedState(positionMs)
    var cues by remember(track) { mutableStateOf(emptyList<Cue>()) }
    LaunchedEffect(track, delayMs) {
        while (true) {
            cues = track.cuesAt(currentPosition(), delayMs)
            delay(65)
        }
    }
    AndroidView(
        factory = { context -> SubtitleView(context).apply { setUserDefaultStyle(); setUserDefaultTextSize() } },
        update = { it.setCues(cues) },
        modifier = modifier,
    )
}
