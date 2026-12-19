package com.nowen.video.v2.feature.main

import android.content.res.Configuration
import android.os.SystemClock
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.filled.FastForward
import androidx.compose.material.icons.filled.FastRewind
import androidx.compose.material3.SliderDefaults
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.AspectRatio
import androidx.compose.material.icons.filled.FormatListNumbered
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Pause
import androidx.compose.material.icons.filled.PictureInPictureAlt
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.automirrored.filled.QueueMusic
import androidx.compose.material.icons.filled.Remove
import androidx.compose.material.icons.filled.SkipNext
import androidx.compose.material.icons.filled.SkipPrevious
import androidx.compose.material.icons.filled.Subtitles
import androidx.compose.material3.Icon
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

private const val LONG_PRESS_BOOST_SPEED = 2f
private const val DOUBLE_TAP_SEEK_MS = 10_000L
private const val HORIZONTAL_SEEK_RANGE_MS = 60_000L
private const val DOUBLE_TAP_TIMEOUT_MS = 300L
private val PLAYER_CONTROL_SIZE = 48.dp
private val PLAYER_ICON_SIZE = 18.dp

internal fun playerDoubleTapSeekDeltaMs(x: Float, width: Float): Long =
    if (x < width / 2f) -DOUBLE_TAP_SEEK_MS else DOUBLE_TAP_SEEK_MS

internal fun temporaryBoostSpeed(currentSpeed: Float, configuredSpeed: Float = LONG_PRESS_BOOST_SPEED): Float =
    maxOf(currentSpeed, configuredSpeed.coerceIn(2f, 8f))

internal fun horizontalSeekDeltaMs(deltaX: Float, width: Float): Long {
    if (width <= 0f) return 0L
    return (deltaX / width * HORIZONTAL_SEEK_RANGE_MS).toLong()
}

internal fun verticalControlDelta(current: Float, deltaY: Float, height: Float): Float {
    if (height <= 0f) return current.coerceIn(0f, 1f)
    return (current - deltaY / height).coerceIn(0f, 1f)
}

internal fun verticalVolumeDelta(current: Int, deltaY: Float, height: Float, maximum: Int): Int {
    if (height <= 0f || maximum <= 0) return current.coerceIn(0, maximum)
    return (current - (deltaY / height * maximum).toInt()).coerceIn(0, maximum)
}

@Composable
internal fun rememberPictureInPictureMode(): Boolean {
    val context = LocalContext.current
    val host = remember(context) { context.findPlaybackPictureInPictureHost() }
    val fallback = remember { MutableStateFlow(false) }
    val inPictureInPictureMode by (host?.pictureInPictureMode ?: fallback).collectAsState()
    return inPictureInPictureMode
}

@Composable
internal fun PlayerGestureLayer(
    currentSpeed: Float,
    longPressBoostSpeed: Float,
    enabled: Boolean,
    onTap: () -> Unit,
    onSeekBy: (Long) -> Unit,
    onSeekDelta: (Long) -> Unit = onSeekBy,
    onSeekFinished: () -> Unit = {},
    onBrightnessChange: (Float) -> Unit = {},
    onVolumeChange: (Float) -> Unit = {},
    onBoostStart: (Float) -> Unit,
    onBoostEnd: (Float) -> Unit,
    modifier: Modifier = Modifier,
) {
    val viewConfiguration = LocalViewConfiguration.current
    val hapticFeedback = LocalHapticFeedback.current
    val inPictureInPictureMode = rememberPictureInPictureMode()
    val seekBy by rememberUpdatedState(onSeekBy)
    val seekByDrag by rememberUpdatedState(onSeekDelta)

    Box(
        modifier = modifier.pointerInput(currentSpeed, longPressBoostSpeed, enabled, inPictureInPictureMode) {
            if (!enabled || inPictureInPictureMode) return@pointerInput
            var lastTapTimeMs = 0L
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                val start = down.position
                var last = start
                var mode: GestureMode? = null
                var moved = false
                var released = false
                var seekDeltaMs = 0L
                var boostStarted = false
                while (!released) {
                    val event = if (mode == null && !boostStarted) {
                        withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis.toLong()) {
                            awaitPointerEvent(PointerEventPass.Main)
                        }
                    } else {
                        awaitPointerEvent(PointerEventPass.Main)
                    }
                    if (event == null) {
                        mode = GestureMode.BOOST
                        boostStarted = true
                        hapticFeedback.performHapticFeedback(HapticFeedbackType.LongPress)
                        onBoostStart(temporaryBoostSpeed(currentSpeed, longPressBoostSpeed))
                        continue
                    }
                    val change = event.changes.firstOrNull { it.id == down.id } ?: break
                    if (!change.pressed) {
                        released = true
                        break
                    }
                    val delta = change.position - last
                    val total = change.position - start
                    if (mode == null && total.getDistance() > viewConfiguration.touchSlop) {
                        moved = true
                        mode = if (kotlin.math.abs(total.x) >= kotlin.math.abs(total.y)) {
                            GestureMode.SEEK
                        } else if (start.x < size.width / 2f) {
                            GestureMode.BRIGHTNESS
                        } else {
                            GestureMode.VOLUME
                        }
                    }
                    when (mode) {
                        GestureMode.SEEK -> seekDeltaMs += horizontalSeekDeltaMs(delta.x, size.width.toFloat())
                        GestureMode.BRIGHTNESS -> onBrightnessChange(delta.y / size.height.toFloat())
                        GestureMode.VOLUME -> onVolumeChange(delta.y / size.height.toFloat())
                        else -> Unit
                    }
                    last = change.position
                    change.consume()
                }
                if (mode == GestureMode.SEEK && seekDeltaMs != 0L) seekByDrag(seekDeltaMs)
                if (boostStarted) onBoostEnd(currentSpeed)
                if (!moved && mode == null) {
                    val now = SystemClock.elapsedRealtime()
                    if (now - lastTapTimeMs <= DOUBLE_TAP_TIMEOUT_MS) {
                        seekBy(playerDoubleTapSeekDeltaMs(start.x, size.width.toFloat()))
                        lastTapTimeMs = 0L
                    } else {
                        onTap()
                        lastTapTimeMs = now
                    }
                }
            }
        },
    )
}

private enum class GestureMode { SEEK, BRIGHTNESS, VOLUME, BOOST }

@Composable
fun NowenPlayerControls(
    visible: Boolean,
    title: String,
    isPlaying: Boolean,
    positionMs: Long,
    durationMs: Long,
    bufferedPositionMs: Long = 0L,
    seekPreviewMs: Long?,
    playbackSpeed: Float,
    boostingSpeed: Float?,
    seekingEnabled: Boolean,
    onBack: () -> Unit,
    onSettings: () -> Unit,
    onAspectClick: () -> Unit = {},
    resizeMode: Int = 0,
    onResizeModeChange: (Int) -> Unit = {},
    hasNextEpisode: Boolean = false,
    onNextEpisode: () -> Unit = {},
    onPlayPause: () -> Unit,
    onSeekBy: (Long) -> Unit,
    onSeekFractionChange: (Float) -> Unit,
    onSeekFinished: () -> Unit,
    onSpeedClick: () -> Unit,
    onPictureInPicture: () -> Unit = {},
    pictureInPictureAvailable: Boolean = false,
    hasPreviousEpisode: Boolean = false,
    onPreviousEpisode: () -> Unit = {},
    hasAudioTracks: Boolean = false,
    onAudioClick: () -> Unit = onSettings,
    hasSubtitleTracks: Boolean = false,
    subtitleActive: Boolean = false,
    onSubtitleClick: () -> Unit = onSettings,
    hasEpisodeList: Boolean = false,
    onEpisodeListClick: () -> Unit = {},
    onSpeedDecrease: () -> Unit = {},
    onSpeedIncrease: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val inPictureInPictureMode = rememberPictureInPictureMode()
    val landscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
    var showAspectMenu by remember { mutableStateOf(false) }

    Box(modifier = modifier.fillMaxSize()) {
        AnimatedVisibility(
            visible = visible && !inPictureInPictureMode,
            enter = fadeIn(tween(150)) + slideInVertically(tween(150)) { it / 16 },
            exit = fadeOut(tween(120)) + slideOutVertically(tween(120)) { it / 16 },
        ) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(
                        Brush.verticalGradient(
                            0f to Color.Black.copy(alpha = 0.66f),
                            0.22f to Color.Transparent,
                            0.70f to Color.Transparent,
                            1f to Color.Black.copy(alpha = 0.84f),
                        ),
                    ),
            ) {
                PlayerTopBar(
                    title = title,
                    onBack = onBack,
                    onSettings = onSettings,
                    onAspectClick = {
                        showAspectMenu = !showAspectMenu
                        onAspectClick()
                    },
                    resizeMode = resizeMode,
                    onResizeModeChange = { mode ->
                        showAspectMenu = false
                        onResizeModeChange(mode)
                    },
                    showAspectMenu = showAspectMenu,
                    onPictureInPicture = onPictureInPicture,
                    pictureInPictureAvailable = pictureInPictureAvailable,
                    landscape = landscape,
                    modifier = Modifier.align(Alignment.TopCenter),
                )

                PlayerBottomControls(
                    isPlaying = isPlaying,
                    onPlayPause = onPlayPause,
                    positionMs = positionMs,
                    durationMs = durationMs,
                    bufferedPositionMs = bufferedPositionMs,
                    seekPreviewMs = seekPreviewMs,
                    seekingEnabled = seekingEnabled,
                    landscape = landscape,
                    hasPreviousEpisode = hasPreviousEpisode,
                    onPreviousEpisode = onPreviousEpisode,
                    hasNextEpisode = hasNextEpisode,
                    onNextEpisode = onNextEpisode,
                    hasAudioTracks = hasAudioTracks,
                    onAudioClick = onAudioClick,
                    hasSubtitleTracks = hasSubtitleTracks,
                    subtitleActive = subtitleActive,
                    onSubtitleClick = onSubtitleClick,
                    hasEpisodeList = hasEpisodeList,
                    onEpisodeListClick = onEpisodeListClick,
                    playbackSpeed = playbackSpeed,
                    onSpeedClick = onSpeedClick,
                    onSpeedDecrease = onSpeedDecrease,
                    onSpeedIncrease = onSpeedIncrease,
                    onSeekBy = onSeekBy,
                    onSeekFractionChange = onSeekFractionChange,
                    onSeekFinished = onSeekFinished,
                    modifier = Modifier.fillMaxSize(),
                )


            }
        }

        if (boostingSpeed != null && !inPictureInPictureMode) {
            Surface(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.statusBars)
                    .padding(top = 62.dp),
                shape = MaterialTheme.shapes.extraLarge,
                color = Color.Black.copy(alpha = 0.72f),
            ) {
                Text(
                    text = "» ${speedDisplayLabel(boostingSpeed)} 快速播放",
                    color = Color.White,
                    style = MaterialTheme.typography.labelLarge,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 9.dp),
                )
            }
        }
    }
}

@Composable
private fun PlayerTopBar(
    title: String,
    onBack: () -> Unit,
    onSettings: () -> Unit,
    onAspectClick: () -> Unit,
    resizeMode: Int,
    onResizeModeChange: (Int) -> Unit,
    showAspectMenu: Boolean,
    onPictureInPicture: () -> Unit,
    pictureInPictureAvailable: Boolean,
    landscape: Boolean,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier.fillMaxWidth()
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = if (landscape) 12.dp else 6.dp, vertical = 4.dp),
    ) {
        PlayerIconButton(onClick = onBack, modifier = Modifier.align(Alignment.TopStart)) {
            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "退出播放", tint = Color.White, modifier = Modifier.size(PLAYER_ICON_SIZE))
        }
        Text(
            text = title, color = Color.White, style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.align(Alignment.CenterStart).fillMaxWidth()
                .padding(start = 50.dp, end = if (pictureInPictureAvailable) 146.dp else 100.dp),
        )
        Row(
            modifier = Modifier.align(Alignment.TopEnd),
            horizontalArrangement = Arrangement.spacedBy(0.dp),
        ) {
            Box {
                PlayerIconButton(onClick = onAspectClick) {
                    Icon(Icons.Default.AspectRatio, contentDescription = "画面比例", tint = Color.White, modifier = Modifier.size(PLAYER_ICON_SIZE))
                }
                DropdownMenu(
                    expanded = showAspectMenu,
                    onDismissRequest = { onResizeModeChange(resizeMode) },
                ) {
                    listOf("适应" to 0, "裁切" to 1, "拉伸" to 2).forEach { (label, mode) ->
                        DropdownMenuItem(
                            text = { Text(label) },
                            onClick = { onResizeModeChange(mode) },
                        )
                    }
                }
            }
            if (pictureInPictureAvailable) {
                PlayerIconButton(onClick = onPictureInPicture) {
                    Icon(Icons.Default.PictureInPictureAlt, contentDescription = "画中画", tint = Color.White, modifier = Modifier.size(PLAYER_ICON_SIZE))
                }
            }
            PlayerIconButton(onClick = onSettings) {
                Icon(Icons.Default.MoreVert, contentDescription = "更多播放选项", tint = Color.White, modifier = Modifier.size(PLAYER_ICON_SIZE))
            }
        }
    }
}

@Composable
private fun PlayerBottomControls(
    isPlaying: Boolean,
    onPlayPause: () -> Unit,
    positionMs: Long,
    durationMs: Long,
    bufferedPositionMs: Long,
    seekPreviewMs: Long?,
    seekingEnabled: Boolean,
    landscape: Boolean,
    hasPreviousEpisode: Boolean,
    onPreviousEpisode: () -> Unit,
    hasNextEpisode: Boolean,
    onNextEpisode: () -> Unit,
    hasAudioTracks: Boolean,
    onAudioClick: () -> Unit,
    hasSubtitleTracks: Boolean,
    subtitleActive: Boolean,
    onSubtitleClick: () -> Unit,
    hasEpisodeList: Boolean,
    onEpisodeListClick: () -> Unit,
    playbackSpeed: Float,
    onSpeedClick: () -> Unit,
    onSpeedDecrease: () -> Unit,
    onSpeedIncrease: () -> Unit,
    onSeekBy: (Long) -> Unit,
    onSeekFractionChange: (Float) -> Unit,
    onSeekFinished: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val preview = seekPreviewMs ?: positionMs
    val canSeek = seekingEnabled && durationMs > 0L
    Box(modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))) {
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = if (landscape) 15.dp else 10.dp, vertical = 5.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(formatPlaybackTime(preview), color = Color.White, style = MaterialTheme.typography.labelSmall)
                PlaybackTimeline(
                    played = timelineFraction(preview, durationMs),
                    buffered = timelineFraction(bufferedPositionMs, durationMs),
                    enabled = canSeek,
                    onChange = onSeekFractionChange,
                    onFinished = onSeekFinished,
                    modifier = Modifier.weight(1f).padding(horizontal = 7.dp),
                )
                Text(formatPlaybackTime(durationMs), color = Color.White.copy(alpha = .75f), style = MaterialTheme.typography.labelSmall)
            }
            val transport: @Composable () -> Unit = {
                if (landscape && hasPreviousEpisode) {
                    PlayerIconButton(onClick = onPreviousEpisode) {
                        Icon(Icons.Default.SkipPrevious, "上一集", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                    }
                }
                FixedPlayerSlot(enabled = canSeek, onClick = { onSeekBy(-DOUBLE_TAP_SEEK_MS) }) {
                    Icon(Icons.Default.FastRewind, "后退 10 秒", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                }
                PlayerIconButton(onClick = onPlayPause) {
                    Icon(if (isPlaying) Icons.Default.Pause else Icons.Default.PlayArrow,
                        if (isPlaying) "暂停" else "播放", Modifier.size(23.dp), Color.White)
                }
                FixedPlayerSlot(enabled = canSeek, onClick = { onSeekBy(DOUBLE_TAP_SEEK_MS) }) {
                    Icon(Icons.Default.FastForward, "前进 10 秒", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                }
                if (landscape && hasNextEpisode) {
                    PlayerIconButton(onClick = onNextEpisode) {
                        Icon(Icons.Default.SkipNext, "下一集", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                    }
                }
            }
            val tools: @Composable () -> Unit = {
                if (hasAudioTracks) PlayerIconButton(onClick = onAudioClick) {
                    Icon(Icons.AutoMirrored.Filled.QueueMusic, "音轨", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                }
                if (hasSubtitleTracks) PlayerIconButton(onClick = onSubtitleClick) {
                    Icon(Icons.Default.Subtitles, "字幕", Modifier.size(PLAYER_ICON_SIZE),
                        if (subtitleActive) MaterialTheme.colorScheme.primary else Color.White)
                }
                if (hasEpisodeList) PlayerIconButton(onClick = onEpisodeListClick) {
                    Icon(Icons.Default.FormatListNumbered, "选集", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                }
                Surface(shape = RoundedCornerShape(13.dp), color = Color.White.copy(alpha = .12f)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (landscape) PlayerIconButton(onClick = onSpeedDecrease) {
                            Icon(Icons.Default.Remove, "降低倍速", Modifier.size(16.dp), Color.White)
                        }
                        IconButton(onClick = onSpeedClick, modifier = Modifier.width(62.dp).height(48.dp)
                            .semantics { contentDescription = "播放速度 " + speedDisplayLabel(playbackSpeed) }) {
                            Text(speedDisplayLabel(playbackSpeed), color = Color.White, style = MaterialTheme.typography.labelLarge, maxLines = 1)
                        }
                        if (landscape) PlayerIconButton(onClick = onSpeedIncrease) {
                            Icon(Icons.Default.Add, "提高倍速", Modifier.size(16.dp), Color.White)
                        }
                    }
                }
            }
            val wide = landscape && LocalConfiguration.current.screenWidthDp >= 600
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                transport()
                Spacer(Modifier.weight(1f))
                if (wide) tools()
                if (!landscape && hasNextEpisode) PlayerIconButton(onClick = onNextEpisode) {
                    Icon(Icons.Default.SkipNext, "下一集", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                }
            }
            if (!wide) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                    if (!landscape && hasPreviousEpisode) PlayerIconButton(onClick = onPreviousEpisode) {
                        Icon(Icons.Default.SkipPrevious, "上一集", Modifier.size(PLAYER_ICON_SIZE), Color.White)
                    }
                    tools()
                }
            }
        }
    }
}

/** Keep the Material slider's hit target and accessibility, and paint a slimmer Web-style timeline. */
@Composable
private fun PlaybackTimeline(
    played: Float,
    buffered: Float,
    enabled: Boolean,
    onChange: (Float) -> Unit,
    onFinished: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val accent = MaterialTheme.colorScheme.primary
    Box(modifier.height(42.dp), contentAlignment = Alignment.Center) {
        Canvas(Modifier.fillMaxWidth().height(14.dp).padding(horizontal = 8.dp)) {
            val y = size.height / 2f
            fun line(fraction: Float, color: Color) {
                if (fraction > 0f) drawLine(color, Offset(0f, y), Offset(size.width * fraction, y), 4.dp.toPx(), StrokeCap.Round)
            }
            line(1f, Color.White.copy(alpha = .22f))
            line(maxOf(buffered, played), Color.White.copy(alpha = .44f))
            line(played, accent)
            if (enabled) drawCircle(accent, 5.dp.toPx(), Offset(size.width * played, y))
        }
        Slider(
            value = played, onValueChange = onChange, onValueChangeFinished = onFinished, enabled = enabled,
            modifier = Modifier.fillMaxWidth().semantics { contentDescription = "播放进度" },
            colors = SliderDefaults.colors(
                thumbColor = Color.Transparent, activeTrackColor = Color.Transparent, inactiveTrackColor = Color.Transparent,
                disabledThumbColor = Color.Transparent, disabledActiveTrackColor = Color.Transparent, disabledInactiveTrackColor = Color.Transparent,
            ),
        )
    }
}

@Composable
private fun FixedPlayerSlot(
    enabled: Boolean,
    onClick: () -> Unit,
    content: @Composable () -> Unit,
) {
    IconButton(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.size(PLAYER_CONTROL_SIZE),
    ) { content() }
}

@Composable
private fun PlayerIconButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    IconButton(onClick = onClick, modifier = modifier.size(PLAYER_CONTROL_SIZE)) { content() }
}

internal fun speedDisplayLabel(speed: Float): String =
    if (speed == 1f) "1.0×" else "${speed.toString().removeSuffix(".0")}×"
