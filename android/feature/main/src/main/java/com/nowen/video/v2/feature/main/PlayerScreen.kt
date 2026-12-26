package com.nowen.video.v2.feature.main

import android.media.AudioManager
import android.net.Uri
import android.os.SystemClock
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.viewModelScope
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.ui.PlayerView
import com.nowen.video.v2.core.data.CatalogRepository
import com.nowen.video.v2.core.data.DanmakuPreferences
import com.nowen.video.v2.core.data.DanmakuPreferencesStore
import com.nowen.video.v2.core.data.DanmakuRepository
import com.nowen.video.v2.core.data.PlayerPreferencesStore
import com.nowen.video.v2.core.data.ProgressRepository
import com.nowen.video.v2.core.data.supportedPlaybackSpeeds
import com.nowen.video.v2.core.data.ServerSessionStore
import com.nowen.video.v2.core.data.SeriesRepository
import com.nowen.video.v2.core.designsystem.HillsPrimaryAction
import com.nowen.video.v2.core.designsystem.HillsSecondaryAction
import com.nowen.video.v2.core.designsystem.HillsState
import com.nowen.video.v2.core.model.CreatePlaybackSessionRequest
import com.nowen.video.v2.core.model.DanmakuCue
import com.nowen.video.v2.core.model.MediaDetail
import com.nowen.video.v2.core.model.PlaybackPlan
import com.nowen.video.v2.core.model.PlaybackSessionHeartbeatRequest
import com.nowen.video.v2.core.model.PlaybackSessionResult
import com.nowen.video.v2.core.model.RestartPlaybackSessionRequest
import com.nowen.video.v2.core.model.SubtitleTrack
import com.nowen.video.v2.core.model.OnlineSubtitleResult
import com.nowen.video.v2.core.model.episodeDisplayName
import com.nowen.video.v2.core.model.seasonDisplayName
import com.nowen.video.v2.core.model.userEpisodeTitle
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import javax.inject.Inject
import kotlin.math.abs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

private const val PERIODIC_PROGRESS_INTERVAL_MS = 10_000L
private const val MIN_PROGRESS_DELTA_MS = 2_000L
private const val MIN_PROGRESS_INTERVAL_MS = 8_000L
private const val NEXT_EPISODE_COUNTDOWN_SECONDS = 5
private const val FALLBACK_NOTICE_DURATION_MS = 4_000L
private const val DEFAULT_SESSION_HEARTBEAT_INTERVAL_MS = 15_000L
private const val PLAYER_CONTROLS_TIMEOUT_MS = 3_500L

data class PlayerUiState(
    val loading: Boolean = true,
    val title: String = "",
    val playbackUrl: String = "",
    val resumePositionMs: Long = 0L,
    val mediaDurationMs: Long = 0L,
    val externalSubtitles: List<SubtitleTrack> = emptyList(),
    val autoSubtitleDownload: Boolean = false,
    val subtitleInventoryEmpty: Boolean = false,
    val downloadedCaptions: DownloadedCaptionTrack? = null,
    val showDownloadedCaptions: Boolean = false,
    val nextEpisode: MediaDetail? = null,
    val previousEpisode: MediaDetail? = null,
    val seriesEpisodes: List<MediaDetail> = emptyList(),
    val playbackDiagnostics: PlaybackDiagnostics = PlaybackDiagnostics(),
    val fallbackNotice: String? = null,
    val playbackSpeed: Float = 1f,
    val longPressBoostSpeed: Float = 2f,
    val resizeMode: Int = 0,
    val autoPlayNext: Boolean = true,
    val progressQueued: Boolean = false,
    val sessionManaged: Boolean = false,
    val sessionId: String = "",
    val sessionGenerationId: Long = 0L,
    val sourceOffsetMs: Long = 0L,
    val remuxSeekCount: Int = 0,
    val directReloadCount: Int = 0,
    val directRetryPositionMs: Long? = null,
    val directAutoRetryUsed: Boolean = false,
    val sessionHeartbeatIntervalMs: Long = DEFAULT_SESSION_HEARTBEAT_INTERVAL_MS,
    val sessionProfileId: String = "auto",
    val sessionMaxBitrate: Int = 0,
    val sessionAudioTrack: Int = 0,
    val sessionSubtitleTrack: Int = -1,
    val sessionBurnSubtitle: Boolean = false,
    val sessionRestarting: Boolean = false,
    val danmakuCues: List<DanmakuCue> = emptyList(),
    val danmakuLoading: Boolean = false,
    val danmakuError: String? = null,
    val error: String? = null,
)

@HiltViewModel
class PlayerViewModel @Inject constructor(
    private val repository: CatalogRepository,
    private val progressRepository: ProgressRepository,
    private val preferencesStore: PlayerPreferencesStore,
    private val danmakuRepository: DanmakuRepository,
    private val danmakuPreferencesStore: DanmakuPreferencesStore,
    private val seriesRepository: SeriesRepository,
    val sessionStore: ServerSessionStore,
) : ViewModel() {
    val danmakuPreferences = danmakuPreferencesStore.preferences
    private val _state = MutableStateFlow(PlayerUiState())
    val state: StateFlow<PlayerUiState> = _state
    private val sessionOperationMutex = Mutex()
    private val cleanupScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var loadedId: String? = null
    private var danmakuGeneration = 0L
    private var danmakuJob: Job? = null
    private var danmakuTitle = ""
    private var danmakuSeason = 0
    private var danmakuEpisode = 0
    private var danmakuDuration = 0.0
    private var lastReportedPositionMs = -1L
    private var lastReportElapsedMs = 0L

    init {
        viewModelScope.launch {
            preferencesStore.preferences.collectLatest { preferences ->
                _state.update {
                    it.copy(
                        playbackSpeed = preferences.playbackSpeed,
                        longPressBoostSpeed = preferences.longPressBoostSpeed,
                        resizeMode = preferences.resizeMode,
                        autoPlayNext = preferences.autoPlayNext,
                        autoSubtitleDownload = preferences.autoSubtitleDownload,
                    )
                }
            }
        }
    }

    fun load(mediaId: String) {
        if (loadedId == mediaId && _state.value.playbackUrl.isNotBlank()) return
        loadedId = mediaId
        val generation = ++danmakuGeneration
        danmakuJob?.cancel()
        danmakuJob = null
        detachPlaybackSession("media_changed")
        viewModelScope.launch {
            _state.update {
                it.copy(
                    loading = true,
                    title = "",
                    playbackUrl = "",
                    danmakuCues = emptyList(),
                    danmakuLoading = false,
                    danmakuError = null,
                    resumePositionMs = 0L,
                    mediaDurationMs = 0L,
                    externalSubtitles = emptyList(),
                    subtitleInventoryEmpty = false,
                    downloadedCaptions = null,
                    showDownloadedCaptions = false,
                    nextEpisode = null,
                    previousEpisode = null,
                    seriesEpisodes = emptyList(),
                    playbackDiagnostics = PlaybackDiagnostics(),
                    fallbackNotice = null,
                    sessionManaged = false,
                    sessionId = "",
                    sessionGenerationId = 0L,
                    sourceOffsetMs = 0L,
                    remuxSeekCount = 0,
                    directReloadCount = 0,
                    directRetryPositionMs = null,
                    directAutoRetryUsed = false,
                    sessionHeartbeatIntervalMs = DEFAULT_SESSION_HEARTBEAT_INTERVAL_MS,
                    sessionProfileId = "auto",
                    sessionMaxBitrate = 0,
                    sessionAudioTrack = 0,
                    sessionSubtitleTrack = -1,
                    sessionBurnSubtitle = false,
                    sessionRestarting = false,
                    error = null,
                )
            }
            val stream = repository.stream(mediaId).getOrElse { error ->
                _state.update { it.copy(loading = false, error = error.message ?: "播放信息加载失败") }
                return@launch
            }
            val detail = repository.detail(mediaId).getOrNull()
            val subtitles = repository.subtitles(mediaId).getOrNull()
            _state.update {
                it.copy(subtitleInventoryEmpty = subtitles != null && subtitles.embedded.isNullOrEmpty() && subtitles.external.isNullOrEmpty())
            }
            danmakuTitle = detail?.title?.ifBlank { detail.originalTitle }.orEmpty().ifBlank { stream.title }
            danmakuSeason = detail?.seasonNumber ?: 0
            danmakuEpisode = detail?.episodeNumber ?: 0
            danmakuDuration = stream.duration
            val danmakuPreferences = danmakuPreferencesStore.preferences.first()
            if (danmakuPreferences.enabled && danmakuPreferences.autoMatch && danmakuPreferences.apiBaseUrl.isNotBlank()) {
                requestDanmaku(generation)
            }
            val seriesEpisodes = detail?.seriesId
                ?.takeIf(String::isNotBlank)
                ?.let { seriesRepository.seasons(it).getOrNull().orEmpty() }
                ?.let(::flattenSeriesEpisodes)
                .orEmpty()
            val currentIndex = seriesEpisodes.indexOfFirst { it.id == mediaId }
            val previousEpisode = currentIndex.takeIf { it > 0 }?.let(seriesEpisodes::getOrNull)
            val nextEpisode = currentIndex.takeIf { it >= 0 }?.let { seriesEpisodes.getOrNull(it + 1) }
                ?: detail
                    ?.takeIf { it.seriesId.isNotBlank() && it.episodeNumber > 0 }
                    ?.let {
                        repository.nextEpisode(
                            seriesId = it.seriesId,
                            season = it.seasonNumber,
                            episode = it.episodeNumber,
                        ).getOrNull()
                    }
            val resumeMs = (progressRepository.restorePosition(mediaId, stream.duration) * 1_000)
                .toLong()
                .coerceAtLeast(0L)
            val baseUrl = sessionStore.snapshot.value.activeServer?.baseUrl
            val plan = stream.playbackPlan
            val title = detail?.displayTitle?.takeIf(String::isNotBlank) ?: stream.title
            val durationMs = (stream.duration * 1_000).toLong().coerceAtLeast(0L)

            if (plan?.requiresEphemeralSession == true) {
                val sessionResult = repository.createPlaybackSession(
                    CreatePlaybackSessionRequest(
                        mediaId = mediaId,
                        profileId = plan.sessionTemplate?.profileId.orEmpty().ifBlank { "auto" },
                        startPositionMs = resumeMs,
                        audioTrack = _state.value.sessionAudioTrack,
                        subtitleTrack = _state.value.sessionSubtitleTrack,
                        burnSubtitle = _state.value.sessionBurnSubtitle,
                        maxBitrate = plan.sessionTemplate?.maxBitrate ?: 0,
                    ),
                ).getOrElse { error ->
                    _state.update {
                        it.copy(
                            loading = false,
                            title = title,
                            mediaDurationMs = durationMs,
                            error = error.message ?: "实时转码会话启动失败",
                        )
                    }
                    return@launch
                }
                val playlist = resolveServerResource(baseUrl, sessionResult.playlistUrl)
                if (playlist.isNullOrBlank()) {
                    closeSessionAsync(sessionResult.session.id, "missing_playlist_url")
                    _state.update {
                        it.copy(
                            loading = false,
                            title = title,
                            mediaDurationMs = durationMs,
                            error = "服务器未返回会话播放地址",
                        )
                    }
                    return@launch
                }
                applySessionResult(
                    title = title,
                    durationMs = durationMs,
                    subtitles = subtitles?.external.orEmpty(),
                    nextEpisode = nextEpisode,
                    previousEpisode = previousEpisode,
                    seriesEpisodes = seriesEpisodes,
                    plan = plan,
                    result = sessionResult,
                    playlistUrl = playlist,
                    offsetMs = resumeMs,
                    notice = null,
                )
                return@launch
            }

            // Plain Remux copies the A/V codecs but drops embedded subtitles. Media3 can
            // read the original MKV, so keep those tracks when the A/V codecs are compatible.
            val preserveEmbeddedSubtitles = stream.playbackMethod == "remux" &&
                stream.fileExt.equals(".mkv", ignoreCase = true) &&
                subtitles?.embedded?.isNotEmpty() == true
            val playbackPath = if (preserveEmbeddedSubtitles) {
                "/api/stream/${Uri.encode(mediaId)}/direct"
            } else stream.preferredUrl
            val resolved = resolveServerResource(baseUrl, playbackPath)
            if (resolved.isNullOrBlank()) {
                _state.update { it.copy(loading = false, error = "服务器没有返回可播放地址") }
                return@launch
            }
            val fallbackResolved = resolveServerResource(baseUrl, stream.fallbackUrl)
                ?.takeUnless { it == resolved }
                .orEmpty()
            val fallbackMethod = plan?.fallbackMethod.orEmpty()
            val diagnostics = PlaybackDiagnostics(
                method = if (preserveEmbeddedSubtitles) "direct" else stream.playbackMethod,
                methodLabel = if (preserveEmbeddedSubtitles) playbackMethodLabel("direct") else stream.playbackMethodLabel,
                reasonCode = if (preserveEmbeddedSubtitles) "android_matroska_subtitles" else stream.playbackReasonCode,
                reason = if (preserveEmbeddedSubtitles) "直接播放 MKV，保留内嵌字幕" else stream.playbackReason,
                fallbackUrl = fallbackResolved,
                fallbackMethod = fallbackMethod,
                fallbackMethodLabel = playbackMethodLabel(fallbackMethod),
            )
            _state.update {
                it.copy(
                    loading = false,
                    title = title,
                    playbackUrl = resolved,
                    resumePositionMs = if (diagnostics.isRemux) 0L else resumeMs,
                    sourceOffsetMs = if (diagnostics.isRemux) clampRemuxStartMs(resumeMs, durationMs) else 0L,
                    mediaDurationMs = durationMs,
                    externalSubtitles = subtitles?.external.orEmpty(),
                    nextEpisode = nextEpisode,
                    previousEpisode = previousEpisode,
                    seriesEpisodes = seriesEpisodes,
                    playbackDiagnostics = diagnostics,
                )
            }
        }
    }

    private fun applySessionResult(
        title: String,
        durationMs: Long,
        subtitles: List<SubtitleTrack>,
        nextEpisode: MediaDetail?,
        previousEpisode: MediaDetail?,
        seriesEpisodes: List<MediaDetail>,
        plan: PlaybackPlan,
        result: PlaybackSessionResult,
        playlistUrl: String,
        offsetMs: Long,
        notice: String?,
    ) {
        val generation = result.session.generation
        _state.update {
            it.copy(
                loading = false,
                title = title,
                playbackUrl = playlistUrl,
                resumePositionMs = 0L,
                mediaDurationMs = durationMs,
                externalSubtitles = subtitles,
                nextEpisode = nextEpisode,
                previousEpisode = previousEpisode,
                seriesEpisodes = seriesEpisodes,
                playbackDiagnostics = PlaybackDiagnostics(
                    method = "transcode",
                    methodLabel = playbackMethodLabel("transcode"),
                    reasonCode = plan.reasonCode.ifBlank { "playback_session" },
                    reason = plan.reason.ifBlank { "已创建临时实时转码会话" },
                    fallbackUrl = "",
                    fallbackMethod = "",
                    fallbackMethodLabel = "",
                    usingFallback = it.playbackDiagnostics.usingFallback,
                    lastError = it.playbackDiagnostics.lastError,
                ),
                fallbackNotice = notice,
                sessionManaged = true,
                sessionId = result.session.id,
                sessionGenerationId = result.session.currentGenerationId,
                sourceOffsetMs = (generation?.startPositionMs ?: offsetMs).coerceAtLeast(0L),
                sessionHeartbeatIntervalMs = result.heartbeatIntervalSec.coerceAtLeast(5).toLong() * 1_000L,
                sessionProfileId = generation?.profileId?.takeIf(String::isNotBlank)
                    ?: plan.sessionTemplate?.profileId.orEmpty().ifBlank { "auto" },
                sessionMaxBitrate = generation?.maxBitrate?.takeIf { value -> value > 0 }
                    ?: plan.sessionTemplate?.maxBitrate
                    ?: 0,
                sessionAudioTrack = generation?.audioTrack ?: it.sessionAudioTrack,
                sessionSubtitleTrack = generation?.subtitleTrack ?: it.sessionSubtitleTrack,
                sessionBurnSubtitle = generation?.burnSubtitle ?: it.sessionBurnSubtitle,
                sessionRestarting = false,
                error = null,
            )
        }
    }

    fun setPlaybackSpeed(speed: Float) {
        _state.update { it.copy(playbackSpeed = speed) }
        viewModelScope.launch { preferencesStore.setPlaybackSpeed(speed) }
    }

    fun setDanmakuEnabled(enabled: Boolean) {
        viewModelScope.launch {
            danmakuPreferencesStore.setEnabled(enabled)
            if (!enabled) {
                danmakuJob?.cancel()
                _state.update { it.copy(danmakuCues = emptyList(), danmakuLoading = false) }
            }
        }
    }

    fun setDanmakuAutoMatch(enabled: Boolean) {
        viewModelScope.launch { danmakuPreferencesStore.setAutoMatch(enabled) }
    }

    fun setManualDanmakuCues(cues: List<DanmakuCue>) {
        viewModelScope.launch {
            val offsetMs = danmakuPreferencesStore.preferences.first().offsetMs.toLong()
            _state.update {
                it.copy(
                    danmakuCues = cues.map { cue -> cue.copy(shiftMs = cue.shiftMs + offsetMs) },
                    danmakuLoading = false,
                    danmakuError = null,
                )
            }
        }
    }

    fun reloadDanmaku() {
        if (loadedId.isNullOrBlank()) return
        danmakuJob?.cancel()
        requestDanmaku(danmakuGeneration)
    }

    private fun requestDanmaku(generation: Long) {
        danmakuJob?.cancel()
        danmakuJob = viewModelScope.launch {
            val preferences = danmakuPreferencesStore.preferences.first()
            if (!preferences.enabled || preferences.apiBaseUrl.isBlank()) {
                if (generation == danmakuGeneration) {
                    _state.update { it.copy(danmakuCues = emptyList(), danmakuLoading = false, danmakuError = null) }
                }
                return@launch
            }
            _state.update { it.copy(danmakuLoading = true, danmakuError = null) }
            val result = danmakuRepository.loadForMedia(
                title = danmakuTitle,
                season = danmakuSeason,
                episode = danmakuEpisode,
                duration = danmakuDuration,
            )
            if (generation == danmakuGeneration && loadedId != null) {
                _state.update {
                    it.copy(
                        danmakuCues = result.getOrDefault(emptyList()),
                        danmakuLoading = false,
                        danmakuError = result.exceptionOrNull()?.message?.take(160),
                    )
                }
            }
        }
    }

    fun setLongPressBoostSpeed(speed: Float) {
        _state.update { it.copy(longPressBoostSpeed = speed) }
        viewModelScope.launch { preferencesStore.setLongPressBoostSpeed(speed) }
    }

    fun setResizeMode(mode: Int) {
        _state.update { it.copy(resizeMode = mode) }
        viewModelScope.launch { preferencesStore.setResizeMode(mode) }
    }

    fun setAutoPlayNext(enabled: Boolean) {
        _state.update { it.copy(autoPlayNext = enabled) }
        viewModelScope.launch { preferencesStore.setAutoPlayNext(enabled) }
    }

    fun absolutePositionMs(relativePositionMs: Long): Long {
        val current = _state.value
        return absolutePlaybackPositionMs(
            sourceOffsetMs = current.sourceOffsetMs,
            relativePositionMs = relativePositionMs,
        )
    }

    fun seekRemux(targetMs: Long, durationMs: Long) {
        _state.update { current ->
            current.copy(
                sourceOffsetMs = clampRemuxStartMs(targetMs, durationMs),
                remuxSeekCount = current.remuxSeekCount + 1,
            )
        }
    }

    fun restartPlaybackSession(targetPositionMs: Long, reason: String = "seek") {
        val initial = _state.value
        if (!initial.sessionManaged || initial.sessionId.isBlank() || initial.sessionRestarting) return
        val target = clampPlaybackTargetMs(targetPositionMs, initial.mediaDurationMs)
        viewModelScope.launch {
            sessionOperationMutex.withLock {
                val current = _state.value
                if (!current.sessionManaged || current.sessionId != initial.sessionId) return@withLock
                _state.update { it.copy(sessionRestarting = true, fallbackNotice = "正在切换播放位置…") }
                val result = repository.restartPlaybackSession(
                    current.sessionId,
                    RestartPlaybackSessionRequest(
                        profileId = current.sessionProfileId,
                        startPositionMs = target,
                        audioTrack = current.sessionAudioTrack,
                        subtitleTrack = current.sessionSubtitleTrack,
                        burnSubtitle = current.sessionBurnSubtitle,
                        maxBitrate = current.sessionMaxBitrate,
                        reason = reason,
                    ),
                ).getOrElse { error ->
                    _state.update {
                        it.copy(
                            sessionRestarting = false,
                            fallbackNotice = "跳转失败，继续当前播放",
                            playbackDiagnostics = it.playbackDiagnostics.copy(lastError = error.message.orEmpty()),
                        )
                    }
                    return@withLock
                }
                val playlist = resolveServerResource(
                    sessionStore.snapshot.value.activeServer?.baseUrl,
                    result.playlistUrl,
                )
                if (playlist.isNullOrBlank()) {
                    _state.update {
                        it.copy(
                            sessionRestarting = false,
                            fallbackNotice = "跳转失败：服务器未返回播放地址",
                        )
                    }
                    return@withLock
                }
                _state.update {
                    it.copy(
                        playbackUrl = playlist,
                        resumePositionMs = 0L,
                        sessionGenerationId = result.session.currentGenerationId,
                        sourceOffsetMs = (result.session.generation?.startPositionMs ?: target).coerceAtLeast(0L),
                        sessionHeartbeatIntervalMs = result.heartbeatIntervalSec.coerceAtLeast(5).toLong() * 1_000L,
                        sessionProfileId = result.session.generation?.profileId?.takeIf(String::isNotBlank)
                            ?: it.sessionProfileId,
                        sessionRestarting = false,
                        fallbackNotice = "已从 ${formatPlaybackTime(target)} 继续播放",
                        error = null,
                    )
                }
            }
        }
    }

    fun heartbeat(relativePositionMs: Long, relativeBufferedEndMs: Long, paused: Boolean) {
        val current = _state.value
        if (!current.sessionManaged || current.sessionId.isBlank() || current.sessionGenerationId <= 0L) return
        val position = absolutePlaybackPositionMs(current.sourceOffsetMs, relativePositionMs)
        val buffered = absolutePlaybackPositionMs(current.sourceOffsetMs, relativeBufferedEndMs).coerceAtLeast(position)
        viewModelScope.launch {
            repository.heartbeatPlaybackSession(
                current.sessionId,
                PlaybackSessionHeartbeatRequest(
                    generationId = current.sessionGenerationId,
                    positionMs = position,
                    bufferedEndMs = buffered,
                    paused = paused,
                ),
            )
        }
    }

    fun onPlayerError(error: PlaybackException, relativePositionMs: Long) {
        val current = _state.value
        if (current.sessionRestarting) return
        val diagnostics = current.playbackDiagnostics
        val absolutePosition = absolutePlaybackPositionMs(
            current.sourceOffsetMs,
            relativePositionMs,
        )

        if (current.sessionManaged) {
            reportProgress(loadedId.orEmpty(), relativePositionMs, current.mediaDurationMs, true)
            detachPlaybackSession("player_error")
            _state.update {
                it.copy(
                    playbackDiagnostics = diagnostics.copy(lastError = error.errorCodeName),
                    error = error.errorCodeName.ifBlank { error.message ?: "实时转码播放失败" },
                )
            }
            return
        }

        val directRecovery = directSourceRecovery(diagnostics, current.playbackUrl, error.errorCode, current.directAutoRetryUsed)
        if (directRecovery != DirectSourceRecovery.NotDirect) {
            val resume = clampPlaybackTargetMs(
                if (relativePositionMs <= 0L) current.directRetryPositionMs ?: current.resumePositionMs else absolutePosition,
                current.mediaDurationMs,
            )
            _state.update {
                it.copy(
                    playbackDiagnostics = diagnostics.copy(lastError = error.errorCodeName),
                    directRetryPositionMs = resume,
                    directAutoRetryUsed = true,
                    error = directSourceErrorMessage(error.errorCode).takeIf { directRecovery == DirectSourceRecovery.ShowFailure },
                    fallbackNotice = "正在重试直接播放…".takeIf { directRecovery == DirectSourceRecovery.RetrySameSource },
                    resumePositionMs = if (directRecovery == DirectSourceRecovery.RetrySameSource) resume else it.resumePositionMs,
                    directReloadCount = if (directRecovery == DirectSourceRecovery.RetrySameSource) it.directReloadCount + 1 else it.directReloadCount,
                )
            }
            return
        }

        if (diagnostics.fallbackMethod.equals("transcode", ignoreCase = true)) {
            val mediaId = loadedId.orEmpty()
            if (mediaId.isBlank()) return
            viewModelScope.launch {
                sessionOperationMutex.withLock {
                    _state.update { it.copy(sessionRestarting = true, fallbackNotice = "正在切换到兼容转码…") }
                    val fallbackPlan = PlaybackPlan(
                        mediaId = mediaId,
                        method = "transcode",
                        reasonCode = "client_playback_fallback",
                        reason = "原播放方式失败，已切换到临时实时转码",
                        requiresTranscode = true,
                        sessionRequired = true,
                    )
                    val result = repository.createPlaybackSession(
                        CreatePlaybackSessionRequest(
                            mediaId = mediaId,
                            profileId = "auto",
                            startPositionMs = absolutePosition,
                            audioTrack = current.sessionAudioTrack,
                            subtitleTrack = current.sessionSubtitleTrack,
                            burnSubtitle = current.sessionBurnSubtitle,
                        ),
                    ).getOrElse { cause ->
                        _state.update {
                            it.copy(
                                sessionRestarting = false,
                                playbackDiagnostics = diagnostics.copy(lastError = error.errorCodeName),
                                error = cause.message ?: "兼容转码启动失败",
                            )
                        }
                        return@withLock
                    }
                    val playlist = resolveServerResource(
                        sessionStore.snapshot.value.activeServer?.baseUrl,
                        result.playlistUrl,
                    )
                    if (playlist.isNullOrBlank()) {
                        closeSessionAsync(result.session.id, "missing_fallback_playlist")
                        _state.update { it.copy(sessionRestarting = false, error = "兼容转码未返回播放地址") }
                        return@withLock
                    }
                    applySessionResult(
                        title = current.title,
                        durationMs = current.mediaDurationMs,
                        subtitles = current.externalSubtitles,
                        nextEpisode = current.nextEpisode,
                        previousEpisode = current.previousEpisode,
                        seriesEpisodes = current.seriesEpisodes,
                        plan = fallbackPlan,
                        result = result,
                        playlistUrl = playlist,
                        offsetMs = absolutePosition,
                        notice = "播放失败，已切换到兼容转码",
                    )
                    _state.update {
                        it.copy(
                            playbackDiagnostics = it.playbackDiagnostics.copy(
                                usingFallback = true,
                                lastError = error.errorCodeName,
                            ),
                        )
                    }
                }
            }
            return
        }

        if (
            shouldAttemptPlaybackFallback(
                errorCode = error.errorCode,
                currentUrl = current.playbackUrl,
                fallbackUrl = diagnostics.fallbackUrl,
                alreadyUsingFallback = diagnostics.usingFallback,
            )
        ) {
            val fallbackMethod = diagnostics.fallbackMethod.ifBlank { "transcode" }
            val fallbackMethodLabel = diagnostics.fallbackMethodLabel
                .takeUnless { it == "自动选择" }
                ?: playbackMethodLabel(fallbackMethod)
            val previousMethodLabel = diagnostics.methodLabel
            val fallbackDiagnostics = diagnostics.copy(
                method = fallbackMethod,
                methodLabel = fallbackMethodLabel,
                reasonCode = "client_playback_fallback",
                reason = "原播放方式（$previousMethodLabel）失败，已自动切换到服务端备用地址",
                fallbackUrl = "",
                fallbackMethod = "",
                fallbackMethodLabel = "",
                usingFallback = true,
                lastError = error.errorCodeName,
            )
            _state.update {
                it.copy(
                    playbackUrl = diagnostics.fallbackUrl,
                    resumePositionMs = if (fallbackDiagnostics.isRemux) 0L else absolutePosition,
                    sourceOffsetMs = if (fallbackDiagnostics.isRemux) {
                        clampRemuxStartMs(absolutePosition, current.mediaDurationMs)
                    } else 0L,
                    playbackDiagnostics = fallbackDiagnostics,
                    fallbackNotice = "播放失败，已自动切换到$fallbackMethodLabel",
                    error = null,
                )
            }
            return
        }

        _state.update {
            it.copy(
                playbackDiagnostics = diagnostics.copy(lastError = error.errorCodeName),
                error = error.errorCodeName.ifBlank { error.message ?: "播放器发生错误" },
            )
        }
    }

    suspend fun searchOnlineSubtitles(mediaId: String, language: String, keyword: String): List<OnlineSubtitleResult> {
        check(loadedId == mediaId)
        return repository.searchOnlineSubtitles(mediaId, language, keyword, _state.value.title).getOrThrow()
    }

    fun setAutoSubtitleDownload(enabled: Boolean) {
        _state.update { it.copy(autoSubtitleDownload = enabled) }
        viewModelScope.launch { preferencesStore.setAutoSubtitleDownload(enabled) }
    }

    suspend fun autoMatchSubtitle(mediaId: String): Boolean {
        val match = chooseAutoSubtitle(searchOnlineSubtitles(mediaId, autoSubtitleLanguages.joinToString(","), "")) ?: return false
        currentCoroutineContext().ensureActive()
        val snapshot = sessionStore.snapshot.value
        val current = _state.value
        if (loadedId != mediaId || !current.autoSubtitleDownload || !current.subtitleInventoryEmpty ||
            current.externalSubtitles.isNotEmpty() || !snapshot.isAuthenticated || snapshot.user?.childMode != false
        ) return false
        downloadAndUseSubtitle(mediaId, match.id, automatic = true)
        return true
    }

    suspend fun downloadAndUseSubtitle(mediaId: String, fileId: String, automatic: Boolean = false) {
        check(loadedId == mediaId)
        val result = repository.downloadOnlineSubtitle(mediaId, fileId, automatic).getOrThrow()
        currentCoroutineContext().ensureActive()
        if (loadedId != mediaId || (automatic && !_state.value.autoSubtitleDownload)) return
        check(result.filePath.isNotBlank()) { "未收到字幕文件" }
        loadSidecarForPlayback(mediaId, result.asTrack(), automatic, rememberChoice = true)
    }

    private fun captionAccountKey(): String? = sessionStore.snapshot.value.let { snapshot ->
        val server = snapshot.activeServerId ?: return@let null
        val user = snapshot.user?.id ?: return@let null
        "$server:$user"
    }

    suspend fun defaultLocalSidecar(mediaId: String, hasEmbedded: Boolean): SubtitleTrack? {
        val previous = captionAccountKey()?.let { account ->
            try {
                preferencesStore.lastExternalSubtitle(account, mediaId)
            } catch (_: java.io.IOException) { null }
        }
        return preferredLocalSidecar(_state.value.externalSubtitles, previous, hasEmbedded)
    }

    suspend fun loadSidecarForPlayback(
        mediaId: String, track: SubtitleTrack, automatic: Boolean = false, rememberChoice: Boolean = false,
    ) {
        check(loadedId == mediaId)
        val account = captionAccountKey()
        val cached = _state.value.downloadedCaptions?.takeIf { !rememberChoice && it.track.sourcePath == track.sourcePath }
        val captions = cached ?: try {
            val bytes = repository.fetchFreshSidecar(mediaId, track.sourcePath).getOrThrow()
            withContext(Dispatchers.Default) { parseDownloadedCaptions(track, bytes) }
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            throw DownloadedSubtitleLoadException(failure)
        }
        currentCoroutineContext().ensureActive()
        if (loadedId != mediaId || account != captionAccountKey() || (automatic && !_state.value.autoSubtitleDownload)) return
        _state.update { it.copy(downloadedCaptions = captions, showDownloadedCaptions = true) }
        if (rememberChoice && account != null) {
            viewModelScope.launch {
                try { preferencesStore.rememberExternalSubtitle(account, mediaId, track.sourcePath) }
                catch (_: java.io.IOException) { /* Playback does not depend on saving a preference. */ }
            }
        }
    }

    fun showDownloadedSubtitles(enabled: Boolean) {
        _state.update { it.copy(showDownloadedCaptions = enabled && it.downloadedCaptions != null) }
    }

    fun retryDirectPlayback() {
        _state.update { current ->
            val position = current.directRetryPositionMs ?: return@update current
            if (current.error == null || current.playbackUrl.isBlank()) return@update current
            current.copy(
                resumePositionMs = position,
                directReloadCount = current.directReloadCount + 1,
                fallbackNotice = "正在重试直接播放…",
                error = null,
            )
        }
    }

    fun clearFallbackNotice() {
        _state.update { it.copy(fallbackNotice = null) }
    }

    fun reportProgress(mediaId: String, positionMs: Long, durationMs: Long, force: Boolean = false) {
        if (mediaId.isBlank()) return
        val current = _state.value
        val absolutePosition = absolutePlaybackPositionMs(
            current.sourceOffsetMs,
            positionMs,
        )
        val effectiveDuration = current.mediaDurationMs.takeIf { it > 0L } ?: durationMs
        if (absolutePosition <= 0L || effectiveDuration <= 0L) return
        val now = SystemClock.elapsedRealtime()
        if (!force &&
            abs(absolutePosition - lastReportedPositionMs) < MIN_PROGRESS_DELTA_MS &&
            now - lastReportElapsedMs < MIN_PROGRESS_INTERVAL_MS
        ) return
        lastReportedPositionMs = absolutePosition
        lastReportElapsedMs = now
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) {
            withContext(NonCancellable + Dispatchers.IO) {
                val delivery = progressRepository.report(
                    mediaId = mediaId,
                    position = absolutePosition / 1_000.0,
                    duration = effectiveDuration / 1_000.0,
                )
                _state.update { it.copy(progressQueued = delivery.queued) }
            }
        }
    }

    fun closePlaybackSession(reason: String) {
        detachPlaybackSession(reason)
    }

    private fun detachPlaybackSession(reason: String) {
        val sessionId = _state.value.sessionId
        if (sessionId.isBlank()) return
        _state.update {
            it.copy(
                sessionManaged = false,
                sessionId = "",
                sessionGenerationId = 0L,
                sourceOffsetMs = 0L,
                sessionRestarting = false,
            )
        }
        closeSessionAsync(sessionId, reason)
    }

    private fun closeSessionAsync(sessionId: String, reason: String) {
        if (sessionId.isBlank()) return
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) {
            withContext(NonCancellable + Dispatchers.IO) {
                repository.closePlaybackSession(sessionId, reason)
            }
        }
    }

    override fun onCleared() {
        val sessionId = _state.value.sessionId
        if (sessionId.isNotBlank()) {
            cleanupScope.launch {
                try {
                    repository.closePlaybackSession(sessionId, "view_model_cleared")
                } finally {
                    cleanupScope.cancel()
                }
            }
        } else {
            cleanupScope.cancel()
        }
        super.onCleared()
    }
}

@androidx.annotation.OptIn(UnstableApi::class)
@Composable
fun PlayerScreen(
    mediaId: String,
    pictureInPictureAvailable: Boolean = false,
    onBack: () -> Unit,
    onPlayNext: (String) -> Unit,
    viewModel: PlayerViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsState()
    val danmakuPreferences by viewModel.danmakuPreferences.collectAsState(initial = DanmakuPreferences())
    val session by viewModel.sessionStore.snapshot.collectAsState()
    val context = LocalContext.current
    val subtitleScope = rememberCoroutineScope()
    val pictureInPictureHost = remember(context) { context.findPlaybackPictureInPictureHost() }
    val audioManager = remember(context) { context.getSystemService(AudioManager::class.java) }
    val lifecycleOwner = LocalLifecycleOwner.current
    val token = session.token.orEmpty()
    var showSettings by rememberSaveable { mutableStateOf(false) }
    var showDanmakuSearch by rememberSaveable { mutableStateOf(false) }
    var audioTracks by remember { mutableStateOf(emptyList<PlayerTrackChoice>()) }
    var subtitleTracks by remember { mutableStateOf(emptyList<PlayerTrackChoice>()) }
    var audioAutomatic by remember { mutableStateOf(true) }
    var subtitlesDisabled by remember { mutableStateOf(false) }
    var showSubtitlePicker by rememberSaveable(mediaId) { mutableStateOf(false) }
    var showSubtitleSync by rememberSaveable(mediaId) { mutableStateOf(false) }
    var subtitleSelectJob by remember(mediaId) { mutableStateOf<Job?>(null) }
    var triedLocalSubtitle by remember(mediaId) { mutableStateOf(false) }
    var subtitleSyncNotice by remember(mediaId) { mutableStateOf<String?>(null) }
    var subtitleDelayMs by rememberSaveable(mediaId) { mutableIntStateOf(0) }
    var showOnlineSubtitles by rememberSaveable(mediaId) { mutableStateOf(false) }
    var showSpeedPicker by rememberSaveable(mediaId) { mutableStateOf(false) }
    var showAudioPicker by rememberSaveable(mediaId) { mutableStateOf(false) }
    var autoSubtitleApplied by remember(mediaId) { mutableStateOf(false) }
    var subtitleManuallyChosen by rememberSaveable(mediaId) { mutableStateOf(false) }
    var playbackTracksReady by remember(mediaId) { mutableStateOf(false) }
    var triedAutoSubtitle by rememberSaveable(mediaId) { mutableStateOf(false) }
    var autoSubtitleNotice by remember(mediaId) { mutableStateOf<String?>(null) }
    var bufferedPositionMs by remember(mediaId) { mutableStateOf(0L) }
    var buffering by remember(mediaId) { mutableStateOf(false) }
    var playerView by remember { mutableStateOf<PlayerView?>(null) }
    var showNextEpisodePanel by rememberSaveable(mediaId) { mutableStateOf(false) }
    var showEpisodeList by rememberSaveable(mediaId) { mutableStateOf(false) }
    var nextEpisodeCountdown by rememberSaveable(mediaId) { mutableIntStateOf(NEXT_EPISODE_COUNTDOWN_SECONDS) }
    var displayPositionMs by remember(mediaId) { mutableStateOf(0L) }
    var playerDurationMs by remember(mediaId) { mutableStateOf(0L) }
    var seekPreviewMs by remember(mediaId) { mutableStateOf<Long?>(null) }
    var controlsVisible by rememberSaveable(mediaId) { mutableStateOf(false) }
    var controlsEpoch by remember(mediaId) { mutableIntStateOf(0) }
    var isPlaying by remember(mediaId) { mutableStateOf(false) }
    var boostingSpeed by remember(mediaId) { mutableStateOf<Float?>(null) }
    var brightnessValue by remember(mediaId) { mutableStateOf(0.5f) }
    var volumeValue by remember(mediaId) { mutableStateOf(0f) }
    var gestureNotice by remember(mediaId) { mutableStateOf<String?>(null) }

    LaunchedEffect(mediaId) { viewModel.load(mediaId) }

    DisposableEffect(pictureInPictureHost) {
        brightnessValue = pictureInPictureHost?.currentPlaybackScreenBrightness() ?: 0.5f
        volumeValue = audioManager?.let { manager ->
            val maximum = manager.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
            if (maximum > 0) manager.getStreamVolume(AudioManager.STREAM_MUSIC).toFloat() / maximum else 0f
        } ?: 0f
        pictureInPictureHost?.setPlaybackLandscape(true)
        onDispose {
            pictureInPictureHost?.restorePlaybackScreenBrightness()
            pictureInPictureHost?.setPlaybackLandscape(false)
        }
    }

    val player = remember(token) {
        val httpFactory = DefaultHttpDataSource.Factory().apply {
            if (token.isNotBlank()) setDefaultRequestProperties(mapOf("Authorization" to "Bearer $token"))
            setAllowCrossProtocolRedirects(true)
        }
        val dataSourceFactory = DefaultDataSource.Factory(context, httpFactory)
        ExoPlayer.Builder(context)
            .setMediaSourceFactory(DefaultMediaSourceFactory(dataSourceFactory))
            .build()
    }

    fun revealControls() {
        controlsVisible = true
        controlsEpoch += 1
    }

    fun selectSubtitle(choice: PlayerTrackChoice?) {
        subtitleManuallyChosen = true
        subtitleSelectJob?.cancel()
        subtitleSyncNotice = null
        val sidecar = choice?.externalSubtitle
        if (sidecar != null) {
            subtitleSelectJob = subtitleScope.launch {
                try {
                    if (viewModel.state.value.downloadedCaptions?.track?.sourcePath == sidecar.sourcePath) {
                        viewModel.showDownloadedSubtitles(true)
                    } else {
                        viewModel.loadSidecarForPlayback(mediaId, sidecar, rememberChoice = true)
                    }
                } catch (cancelled: kotlinx.coroutines.CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    subtitleSyncNotice = "无法读取所选外挂字幕，当前字幕未更改。"
                    showSubtitlePicker = true
                }
            }
            return
        }
        viewModel.showDownloadedSubtitles(false)
        subtitlesDisabled = choice == null
        player.trackSelectionParameters = if (choice == null) disableTextTracks(player.trackSelectionParameters)
            else applyTrackChoice(player.trackSelectionParameters, C.TRACK_TYPE_TEXT, choice)
    }

    fun selectAudio(choice: PlayerTrackChoice?) {
        audioAutomatic = choice == null
        player.trackSelectionParameters = applyTrackChoice(player.trackSelectionParameters, C.TRACK_TYPE_AUDIO, choice)
    }

    fun reportCurrentProgress(force: Boolean) {
        val current = viewModel.state.value
        val exoDuration = player.duration.takeIf { it != C.TIME_UNSET && it > 0L }
        val duration = current.mediaDurationMs.takeIf { it > 0L }
            ?: exoDuration?.let { viewModel.absolutePositionMs(it) }
            ?: 0L
        viewModel.reportProgress(
            mediaId = mediaId,
            positionMs = player.currentPosition.coerceAtLeast(0L),
            durationMs = duration.coerceAtLeast(0L),
            force = force,
        )
    }

    fun leavePlayback(reason: String, action: () -> Unit) {
        reportCurrentProgress(force = true)
        viewModel.heartbeat(
            relativePositionMs = player.currentPosition.coerceAtLeast(0L),
            relativeBufferedEndMs = player.bufferedPosition.coerceAtLeast(0L),
            paused = true,
        )
        viewModel.closePlaybackSession(reason)
        action()
    }

    fun effectiveDurationMs(): Long = state.mediaDurationMs.takeIf { it > 0L }
        ?: playerDurationMs.takeIf { it > 0L }
        ?: 0L

    fun seekToAbsolute(targetMs: Long, reason: String) {
        val current = viewModel.state.value
        if (current.sessionRestarting) return
        val duration = effectiveDurationMs()
        val target = clampPlaybackTargetMs(targetMs, duration)
        seekPreviewMs = null
        when {
            current.sessionManaged -> {
                player.pause()
                viewModel.restartPlaybackSession(target, reason)
            }
            current.playbackDiagnostics.isRemux -> viewModel.seekRemux(target, duration)
            else -> player.seekTo(target)
        }
        revealControls()
    }

    fun seekBy(deltaMs: Long) {
        val base = viewModel.absolutePositionMs(player.currentPosition)
        seekToAbsolute(base + deltaMs, "android_gesture_seek")
    }

    BackHandler { leavePlayback("navigate_back", onBack) }

    val playbackUri = remember(state.playbackUrl, state.playbackDiagnostics.isRemux, state.sourceOffsetMs) {
        val uri = Uri.parse(state.playbackUrl)
        if (state.playbackDiagnostics.isRemux && state.sourceOffsetMs > 0L) {
            uri.buildUpon()
                .appendQueryParameter("start", BigDecimal.valueOf(state.sourceOffsetMs, 3).toPlainString())
                .build()
        } else uri
    }
    LaunchedEffect(player, playbackUri, state.remuxSeekCount, state.directReloadCount, state.resumePositionMs, state.externalSubtitles, session.activeServer?.baseUrl) {
        if (state.playbackUrl.isNotBlank()) {
            val playWhenReady = !state.playbackDiagnostics.isRemux ||
                player.currentMediaItem?.mediaId != state.playbackUrl || player.playWhenReady
            val item = MediaItem.Builder()
                .setMediaId(state.playbackUrl)
                .setUri(playbackUri)
                .setTag(state.sourceOffsetMs)
                .setSubtitleConfigurations(externalSubtitleConfigurations(session.activeServer?.baseUrl, mediaId, state.externalSubtitles.filterNot(::supportsCaptionOverlay)))
                .build()
            val localStartMs = playerLocalStartMs(state.resumePositionMs, state.sessionManaged || state.playbackDiagnostics.isRemux)
            if (localStartMs > 0L) player.setMediaItem(item, localStartMs)
            else player.setMediaItem(item)
            player.prepare()
            player.playWhenReady = playWhenReady
        }
    }

    val activeDownloadedCaptions = state.downloadedCaptions.takeIf { state.showDownloadedCaptions }
    LaunchedEffect(state.downloadedCaptions) { subtitleDelayMs = 0 }
    LaunchedEffect(player, activeDownloadedCaptions) {
        if (activeDownloadedCaptions != null) {
            subtitleManuallyChosen = true
            subtitlesDisabled = false
            player.trackSelectionParameters = disableTextTracks(player.trackSelectionParameters)
        }
    }
    val librarySidecars = (state.externalSubtitles + listOfNotNull(state.downloadedCaptions?.track))
        .filter(::supportsCaptionOverlay).distinctBy { it.sourcePath }
    val menuSubtitleTracks = subtitleTracks.map {
        if (activeDownloadedCaptions == null) it else it.copy(selected = false)
    } + librarySidecars.mapIndexed { index, track ->
        val label = track.filename.ifBlank { track.displayLabel }.takeLast(100)
        PlayerTrackChoice(null, index, label, selected = activeDownloadedCaptions?.track?.sourcePath == track.sourcePath,
            externalSubtitle = track)
    }

    val canStartLocalSubtitle = playbackTracksReady && !state.loading && state.error == null &&
        librarySidecars.isNotEmpty() && !subtitleManuallyChosen && activeDownloadedCaptions == null && !showOnlineSubtitles
    LaunchedEffect(mediaId, canStartLocalSubtitle) {
        if (!canStartLocalSubtitle || triedLocalSubtitle) return@LaunchedEffect
        triedLocalSubtitle = true
        try {
            val local = viewModel.defaultLocalSidecar(mediaId, hasEmbedded = subtitleTracks.isNotEmpty())
            if (local != null) viewModel.loadSidecarForPlayback(mediaId, local)
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            subtitleSyncNotice = "默认外挂字幕读取失败，可以手动换一条。"
        }
    }

    val allowOnlineSubtitles = session.isAuthenticated && session.user?.childMode == false
    val canAutoMatch = allowOnlineSubtitles && state.autoSubtitleDownload && state.subtitleInventoryEmpty &&
        !state.loading && state.error == null && playbackTracksReady && state.externalSubtitles.isEmpty() &&
        subtitleTracks.isEmpty() && activeDownloadedCaptions == null && !subtitleManuallyChosen && !showOnlineSubtitles

    LaunchedEffect(mediaId, canAutoMatch) {
        if (!canAutoMatch || triedAutoSubtitle) return@LaunchedEffect
        triedAutoSubtitle = true
        autoSubtitleNotice = "正在自动匹配…"
        try {
            autoSubtitleNotice = if (viewModel.autoMatchSubtitle(mediaId)) null
                else "没有找到可自动加载的版本，可手动搜索。"
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            autoSubtitleNotice = null
            throw cancelled
        } catch (_: Exception) {
            autoSubtitleNotice = "自动匹配暂未完成，可手动搜索。"
        }
    }

    LaunchedEffect(state.fallbackNotice) {
        if (state.fallbackNotice != null) {
            delay(FALLBACK_NOTICE_DURATION_MS)
            viewModel.clearFallbackNotice()
        }
    }

    LaunchedEffect(gestureNotice) {
        if (gestureNotice != null) {
            delay(FALLBACK_NOTICE_DURATION_MS)
            gestureNotice = null
        }
    }

    LaunchedEffect(state.playbackSpeed, boostingSpeed) {
        if (boostingSpeed == null) player.setPlaybackSpeed(state.playbackSpeed)
    }

    LaunchedEffect(state.resizeMode, playerView) {
        playerView?.resizeMode = resizeModeForPreference(state.resizeMode)
    }

    LaunchedEffect(controlsVisible, controlsEpoch, isPlaying, showSettings, showSpeedPicker, showAudioPicker, seekPreviewMs != null) {
        if (controlsVisible && isPlaying && !showSettings && !showSpeedPicker && !showAudioPicker && seekPreviewMs == null) {
            delay(PLAYER_CONTROLS_TIMEOUT_MS)
            controlsVisible = false
        }
    }

    LaunchedEffect(player, mediaId) {
        while (true) {
            delay(PERIODIC_PROGRESS_INTERVAL_MS)
            if (player.isPlaying) reportCurrentProgress(force = false)
        }
    }

    LaunchedEffect(player, state.sessionId, state.sessionGenerationId, state.sessionHeartbeatIntervalMs) {
        if (!state.sessionManaged || state.sessionId.isBlank()) return@LaunchedEffect
        while (true) {
            delay(state.sessionHeartbeatIntervalMs.coerceAtLeast(5_000L))
            viewModel.heartbeat(
                relativePositionMs = player.currentPosition.coerceAtLeast(0L),
                relativeBufferedEndMs = player.bufferedPosition.coerceAtLeast(0L),
                paused = !player.isPlaying,
            )
        }
    }

    LaunchedEffect(player, state.sourceOffsetMs, state.mediaDurationMs) {
        while (true) {
            displayPositionMs = viewModel.absolutePositionMs(player.currentPosition)
            bufferedPositionMs = viewModel.absolutePositionMs(player.bufferedPosition).coerceAtLeast(displayPositionMs)
            val reportedDuration = state.mediaDurationMs.takeIf { it > 0L }
            val exoDuration = player.duration.takeIf { it != C.TIME_UNSET && it > 0L }
            playerDurationMs = reportedDuration ?: exoDuration?.let { viewModel.absolutePositionMs(it) }
                ?: playerDurationMs
            delay(250L)
        }
    }

    LaunchedEffect(showNextEpisodePanel, state.autoPlayNext, state.nextEpisode?.id) {
        if (!showNextEpisodePanel || !state.autoPlayNext || state.nextEpisode == null) return@LaunchedEffect
        for (remaining in NEXT_EPISODE_COUNTDOWN_SECONDS downTo 1) {
            nextEpisodeCountdown = remaining
            delay(1_000)
        }
        val next = state.nextEpisode ?: return@LaunchedEffect
        showNextEpisodePanel = false
        leavePlayback("next_media", action = { onPlayNext(next.id) })
    }

    DisposableEffect(player, mediaId, lifecycleOwner) {
        val playerListener = object : Player.Listener {
            override fun onIsPlayingChanged(playing: Boolean) {
                isPlaying = playing
                if (!playing && player.playbackState == Player.STATE_READY) {
                    reportCurrentProgress(force = true)
                    revealControls()
                }
                viewModel.heartbeat(
                    relativePositionMs = player.currentPosition.coerceAtLeast(0L),
                    relativeBufferedEndMs = player.bufferedPosition.coerceAtLeast(0L),
                    paused = !playing,
                )
            }

            override fun onPlaybackStateChanged(playbackState: Int) {
                buffering = playbackState == Player.STATE_BUFFERING
                if (playbackState == Player.STATE_READY) playbackTracksReady = true
                val duration = player.duration.takeIf { it != C.TIME_UNSET && it > 0L }
                if (duration != null) playerDurationMs = viewModel.absolutePositionMs(duration)
                if (playbackState == Player.STATE_ENDED) {
                    val current = viewModel.state.value
                    val relativeEnd = if ((current.sessionManaged || current.playbackDiagnostics.isRemux) && current.mediaDurationMs > 0L) {
                        relativePlaybackPositionMs(
                            sourceOffsetMs = current.sourceOffsetMs,
                            absolutePositionMs = current.mediaDurationMs,
                        )
                    } else {
                        duration ?: player.currentPosition
                    }
                    viewModel.reportProgress(
                        mediaId = mediaId,
                        positionMs = relativeEnd,
                        durationMs = current.mediaDurationMs.takeIf { it > 0L } ?: playerDurationMs,
                        force = true,
                    )
                    viewModel.closePlaybackSession("playback_ended")
                    if (current.nextEpisode != null) {
                        nextEpisodeCountdown = NEXT_EPISODE_COUNTDOWN_SECONDS
                        showNextEpisodePanel = true
                    }
                }
            }

            override fun onTracksChanged(tracks: Tracks) {
                audioTracks = extractTrackChoices(tracks, C.TRACK_TYPE_AUDIO)
                subtitleTracks = extractTrackChoices(tracks, C.TRACK_TYPE_TEXT)
                if (!autoSubtitleApplied && !subtitleManuallyChosen && subtitleTracks.isNotEmpty()) {
                    autoSubtitleApplied = true
                    if (subtitleTracks.none { it.selected }) {
                        player.trackSelectionParameters = applyTrackChoice(
                            player.trackSelectionParameters, C.TRACK_TYPE_TEXT, subtitleTracks.first(),
                        )
                    }
                }
            }

            override fun onPlayerError(error: PlaybackException) {
                viewModel.onPlayerError(error, player.currentPosition)
            }

            override fun onPositionDiscontinuity(
                oldPosition: Player.PositionInfo,
                newPosition: Player.PositionInfo,
                reason: Int,
            ) {
                val current = viewModel.state.value
                if (reason == Player.DISCONTINUITY_REASON_SEEK && current.sessionManaged) {
                    val target = clampPlaybackTargetMs(
                        current.sourceOffsetMs + newPosition.positionMs.coerceAtLeast(0L),
                        current.mediaDurationMs,
                    )
                    player.pause()
                    viewModel.restartPlaybackSession(target, "exo_player_seek")
                } else if (reason == Player.DISCONTINUITY_REASON_SEEK) {
                    reportCurrentProgress(force = true)
                }
            }
        }
        val lifecycleObserver = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) {
                reportCurrentProgress(force = true)
                viewModel.heartbeat(
                    relativePositionMs = player.currentPosition.coerceAtLeast(0L),
                    relativeBufferedEndMs = player.bufferedPosition.coerceAtLeast(0L),
                    paused = true,
                )
            }
        }
        player.addListener(playerListener)
        lifecycleOwner.lifecycle.addObserver(lifecycleObserver)
        onDispose {
            reportCurrentProgress(force = true)
            viewModel.closePlaybackSession("player_disposed")
            lifecycleOwner.lifecycle.removeObserver(lifecycleObserver)
            player.removeListener(playerListener)
            player.release()
        }
    }

    val durationMs = effectiveDurationMs()

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black),
    ) {
        when {
            state.loading -> CircularProgressIndicator(
                modifier = Modifier.align(Alignment.Center),
                color = MaterialTheme.colorScheme.primary,
            )
            state.error != null -> Column(
                modifier = Modifier.align(Alignment.Center).padding(20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                HillsState("无法播放", state.error.orEmpty())
                if (state.directRetryPositionMs != null) {
                    HillsPrimaryAction("重试直接播放", onClick = viewModel::retryDirectPlayback)
                }
                HillsSecondaryAction("返回", onClick = { leavePlayback("playback_error_back", onBack) })
            }
            else -> {
                AndroidView(
                    factory = { viewContext ->
                        PlayerView(viewContext).apply {
                            useController = false
                            this.player = player
                            keepScreenOn = true
                            resizeMode = resizeModeForPreference(state.resizeMode)
                            playerView = this
                        }
                    },
                    update = {
                        it.useController = false
                        it.player = player
                        it.resizeMode = resizeModeForPreference(state.resizeMode)
                        playerView = it
                    },
                    modifier = Modifier.fillMaxSize(),
                )

                if (activeDownloadedCaptions != null) {
                    DownloadedCaptionOverlay(
                        track = activeDownloadedCaptions,
                        positionMs = {
                            val streamStart = player.currentMediaItem?.localConfiguration?.tag as? Long ?: 0L
                            absolutePlaybackPositionMs(streamStart, player.currentPosition)
                        },
                        delayMs = subtitleDelayMs,
                        modifier = Modifier.fillMaxSize(),
                    )
                }

                if (!showSettings && !state.sessionRestarting && danmakuPreferences.enabled) {
                    DanmakuOverlay(
                        cues = state.danmakuCues,
                        positionMs = displayPositionMs,
                        enabled = danmakuPreferences.enabled,
                        mode = danmakuPreferences.mode,
                        fontSizeSp = danmakuPreferences.fontSizeSp,
                        speed = danmakuPreferences.speed,
                        opacity = danmakuPreferences.opacity,
                        maxVisible = danmakuPreferences.maxVisible,
                        modifier = Modifier
                            .align(Alignment.TopCenter)
                            .fillMaxWidth(0.92f),
                    )
                }

                PlayerGestureLayer(
                    currentSpeed = state.playbackSpeed,
                    longPressBoostSpeed = state.longPressBoostSpeed,
                    enabled = !showSettings && !state.sessionRestarting,
                    onTap = {
                        controlsVisible = !controlsVisible
                        controlsEpoch += 1
                    },
                    onSeekBy = ::seekBy,
                    onSeekDelta = { delta ->
                        if (delta != 0L) seekBy(delta)
                    },
                    onBrightnessChange = { delta ->
                        brightnessValue = (brightnessValue - delta).coerceIn(0f, 1f)
                        pictureInPictureHost?.setPlaybackScreenBrightness(brightnessValue)
                        gestureNotice = "亮度 ${(brightnessValue * 100).toInt()}%"
                    },
                    onVolumeChange = { delta ->
                        val manager = audioManager
                        val maximum = manager?.getStreamMaxVolume(AudioManager.STREAM_MUSIC) ?: 0
                        if (manager != null && maximum > 0) {
                            volumeValue = (volumeValue - delta).coerceIn(0f, 1f)
                            manager.setStreamVolume(
                                AudioManager.STREAM_MUSIC,
                                (volumeValue * maximum).toInt().coerceIn(0, maximum),
                                0,
                            )
                            gestureNotice = "音量 ${(volumeValue * 100).toInt()}%"
                        }
                    },
                    onBoostStart = { speed ->
                        boostingSpeed = speed
                        player.setPlaybackSpeed(speed)
                    },
                    onBoostEnd = { restoreSpeed ->
                        boostingSpeed = null
                        player.setPlaybackSpeed(restoreSpeed)
                    },
                    modifier = Modifier.fillMaxSize(),
                )

                NowenPlayerControls(
                    visible = controlsVisible && !showSettings,
                    title = state.title,
                    isPlaying = isPlaying,
                    positionMs = displayPositionMs,
                    durationMs = durationMs,
                    bufferedPositionMs = bufferedPositionMs,
                    seekPreviewMs = seekPreviewMs,
                    playbackSpeed = state.playbackSpeed,
                    boostingSpeed = boostingSpeed,
                    seekingEnabled = !state.sessionRestarting,
                    onBack = { leavePlayback("navigate_back", onBack) },
                    onSettings = {
                        showSettings = true
                        controlsVisible = false
                    },
                    onAspectClick = { controlsVisible = true },
                    resizeMode = state.resizeMode,
                    onResizeModeChange = viewModel::setResizeMode,
                    onPictureInPicture = {
                        if (pictureInPictureAvailable) pictureInPictureHost?.enterPlaybackPictureInPicture()
                    },
                    pictureInPictureAvailable = pictureInPictureAvailable,
                    hasPreviousEpisode = state.previousEpisode != null,
                    onPreviousEpisode = {
                        state.previousEpisode?.let { previous ->
                            leavePlayback("previous_media", action = { onPlayNext(previous.id) })
                        }
                    },
                    hasNextEpisode = state.nextEpisode != null,
                    onNextEpisode = {
                        state.nextEpisode?.let { next ->
                            leavePlayback("next_media", action = { onPlayNext(next.id) })
                        }
                    },
                    hasEpisodeList = state.seriesEpisodes.size > 1,
                    onEpisodeListClick = { showEpisodeList = true },
                    hasAudioTracks = audioTracks.isNotEmpty(),
                    onAudioClick = {
                        showAudioPicker = true
                        revealControls()
                    },
                    hasSubtitleTracks = true,
                    subtitleActive = menuSubtitleTracks.any { it.selected } && !subtitlesDisabled,
                    onSubtitleClick = {
                        showSubtitlePicker = true
                        controlsVisible = false
                    },
                    onPlayPause = {
                        if (player.isPlaying) player.pause() else player.play()
                        revealControls()
                    },
                    onSeekBy = ::seekBy,
                    onSeekFractionChange = { fraction ->
                        if (durationMs > 0L) {
                            seekPreviewMs = (durationMs * fraction).toLong().coerceIn(0L, durationMs)
                        }
                        revealControls()
                    },
                    onSeekFinished = {
                        val target = seekPreviewMs ?: displayPositionMs
                        seekToAbsolute(target, "android_timeline_seek")
                    },
                    onSpeedClick = {
                        showSpeedPicker = true
                        revealControls()
                    },
                    onSpeedDecrease = {
                        viewModel.setPlaybackSpeed(neighborPlaybackSpeed(state.playbackSpeed, -1))
                        revealControls()
                    },
                    onSpeedIncrease = {
                        viewModel.setPlaybackSpeed(neighborPlaybackSpeed(state.playbackSpeed, 1))
                        revealControls()
                    },
                    modifier = Modifier.fillMaxSize(),
                )
            }
        }

        if (buffering && !state.loading && state.error == null && !rememberPictureInPictureMode()) {
            CircularProgressIndicator(Modifier.align(Alignment.Center), color = MaterialTheme.colorScheme.primary)
        }
        val statusNotice = state.fallbackNotice
            ?: when {
                state.sessionRestarting -> "正在生成新的播放时间线…"
                state.progressQueued -> "当前离线，观看进度将在恢复连接后自动同步"
                else -> null
            }
        if (gestureNotice != null && !showSettings) {
            Surface(
                modifier = Modifier.align(Alignment.Center),
                shape = MaterialTheme.shapes.extraLarge,
                color = Color.Black.copy(alpha = 0.72f),
            ) {
                Text(
                    text = gestureNotice.orEmpty(),
                    color = Color.White,
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.padding(horizontal = 22.dp, vertical = 14.dp),
                )
            }
        }

        if (statusNotice != null && !showNextEpisodePanel && !showSettings) {
            Surface(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .windowInsetsPadding(WindowInsets.navigationBars)
                    .padding(horizontal = 16.dp, vertical = if (controlsVisible) 86.dp else 16.dp),
                shape = MaterialTheme.shapes.large,
                color = Color.Black.copy(alpha = 0.76f),
            ) {
                Text(
                    text = statusNotice,
                    color = Color.White,
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                )
            }
        }

        if (showNextEpisodePanel && state.nextEpisode != null) {
            val next = state.nextEpisode!!
            Surface(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .windowInsetsPadding(WindowInsets.navigationBars)
                    .padding(16.dp)
                    .fillMaxWidth(),
                shape = MaterialTheme.shapes.extraLarge,
                color = Color.Black.copy(alpha = 0.86f),
                tonalElevation = 8.dp,
            ) {
                Column(Modifier.padding(18.dp)) {
                    Text(
                        text = if (state.autoPlayNext) "$nextEpisodeCountdown 秒后播放下一集" else "下一集已准备好",
                        color = Color.White,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = "${episodeDisplayName(next.seasonNumber, next.episodeNumber)} · ${next.userEpisodeTitle}",
                        color = Color.White.copy(alpha = 0.72f),
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(top = 4.dp),
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 14.dp),
                        horizontalArrangement = Arrangement.End,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        HillsSecondaryAction(
                            label = "取消",
                            onClick = { showNextEpisodePanel = false },
                            modifier = Modifier.width(92.dp),
                        )
                        Spacer(Modifier.width(8.dp))
                        HillsPrimaryAction(
                            label = "立即播放",
                            onClick = {
                                showNextEpisodePanel = false
                                leavePlayback("next_media", action = { onPlayNext(next.id) })
                            },
                            modifier = Modifier.width(116.dp),
                        )
                    }
                }
            }
        }
    }

    if (showSpeedPicker) {
        NowenSpeedPicker(
            speed = state.playbackSpeed,
            onChange = { viewModel.setPlaybackSpeed(it); revealControls() },
            onDismiss = { showSpeedPicker = false; revealControls() },
        )
    }
    if (showAudioPicker) {
        AudioPickerDialog(
            tracks = audioTracks,
            automatic = audioAutomatic,
            onDismiss = { showAudioPicker = false; revealControls() },
            onSelect = { selectAudio(it); showAudioPicker = false; revealControls() },
        )
    }

    if (showSubtitlePicker) {
        SubtitlePickerDialog(
            tracks = menuSubtitleTracks,
            onOnlineSearch = if (allowOnlineSubtitles) ({
                showSubtitlePicker = false
                showOnlineSubtitles = true
            }) else null,
            syncNotice = subtitleSyncNotice,
            onSync = if (activeDownloadedCaptions != null) ({
                showSubtitlePicker = false
                showSubtitleSync = true
            }) else null,
            autoDownload = state.autoSubtitleDownload,
            autoDownloadNotice = autoSubtitleNotice,
            onAutoDownloadChange = if (allowOnlineSubtitles) ({ enabled ->
                if (enabled) {
                    triedAutoSubtitle = false
                    autoSubtitleNotice = null
                }
                viewModel.setAutoSubtitleDownload(enabled)
            }) else null,
            onDismiss = {
                showSubtitlePicker = false
                revealControls()
            },
            onSelect = { choice ->
                selectSubtitle(choice)
                showSubtitlePicker = false
                revealControls()
            },
        )
    }

    if (showSubtitleSync && activeDownloadedCaptions != null) {
        SubtitleSyncDialog(
            delayMs = subtitleDelayMs,
            onChange = { subtitleDelayMs = it },
            onDismiss = { showSubtitleSync = false; revealControls() },
        )
    }

    if (showOnlineSubtitles && allowOnlineSubtitles) {
        OnlineSubtitleSearchDialog(
            onSearch = { language, keyword -> viewModel.searchOnlineSubtitles(mediaId, language, keyword) },
            onDownload = { result -> viewModel.downloadAndUseSubtitle(mediaId, result.id) },
            onDismiss = { showOnlineSubtitles = false; revealControls() },
        )
    }

    if (showEpisodeList) {
        EpisodePickerDialog(
            title = state.title,
            episodes = state.seriesEpisodes,
            selectedId = mediaId,
            onDismiss = { showEpisodeList = false },
            onSelect = { selected ->
                showEpisodeList = false
                if (selected.id != mediaId) {
                    leavePlayback("episode_selected", action = { onPlayNext(selected.id) })
                }
            },
        )
    }

    if (showDanmakuSearch) {
        DanmakuSearchDialog(
            initialKeyword = state.title,
            onDismiss = { showDanmakuSearch = false },
            onLoaded = viewModel::setManualDanmakuCues,
        )
    }

    if (showSettings) {
        PlayerSettingsSheet(
            onDismiss = {
                showSettings = false
                revealControls()
            },
            playbackDiagnostics = state.playbackDiagnostics,
            playbackSpeed = state.playbackSpeed,
            onPlaybackSpeedChange = viewModel::setPlaybackSpeed,
            longPressBoostSpeed = state.longPressBoostSpeed,
            onLongPressBoostSpeedChange = viewModel::setLongPressBoostSpeed,
            resizeMode = state.resizeMode,
            onResizeModeChange = viewModel::setResizeMode,
            autoPlayNext = state.autoPlayNext,
            onAutoPlayNextChange = viewModel::setAutoPlayNext,
            audioTracks = audioTracks,
            audioAutomatic = audioAutomatic,
            onAudioTrackSelected = ::selectAudio,
            subtitleTracks = menuSubtitleTracks,
            subtitlesDisabled = subtitlesDisabled,
            danmakuAvailable = danmakuPreferences.apiBaseUrl.isNotBlank(),
            onSubtitleTrackSelected = ::selectSubtitle,
            danmakuEnabled = danmakuPreferences.enabled,
            danmakuAutoMatch = danmakuPreferences.autoMatch,
            danmakuLoading = state.danmakuLoading,
            danmakuCueCount = state.danmakuCues.size,
            danmakuError = state.danmakuError,
            onDanmakuEnabledChange = viewModel::setDanmakuEnabled,
            onDanmakuAutoMatchChange = viewModel::setDanmakuAutoMatch,
            onDanmakuSearch = {
                showSettings = false
                showDanmakuSearch = true
            },
            onDanmakuRematch = viewModel::reloadDanmaku,
        )
    }
}

@Composable
private fun EpisodePickerDialog(
    title: String,
    episodes: List<MediaDetail>,
    selectedId: String,
    onDismiss: () -> Unit,
    onSelect: (MediaDetail) -> Unit,
) {
    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 560.dp),
            shape = MaterialTheme.shapes.extraLarge,
            color = MaterialTheme.colorScheme.surface,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(vertical = 18.dp),
            ) {
                Text(
                    text = "选集 · $title",
                    style = MaterialTheme.typography.titleLarge,
                    modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                )
                episodes
                    .groupBy { it.seasonNumber }
                    .toSortedMap(compareBy<Int> { it == 0 }.thenBy { it })
                    .forEach { (season, seasonEpisodes) ->
                        Text(
                            text = seasonDisplayName(season),
                            color = MaterialTheme.colorScheme.primary,
                            style = MaterialTheme.typography.titleMedium,
                            modifier = Modifier.padding(start = 20.dp, end = 20.dp, top = 18.dp, bottom = 6.dp),
                        )
                        seasonEpisodes.forEach { episode ->
                            val selected = episode.id == selectedId
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { onSelect(episode) }
                                    .padding(horizontal = 20.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Column(Modifier.weight(1f)) {
                                    Text(
                                        text = episodeDisplayName(episode.seasonNumber, episode.episodeNumber),
                                        style = MaterialTheme.typography.titleSmall,
                                    )
                                    Text(
                                        text = episode.userEpisodeTitle,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        style = MaterialTheme.typography.bodySmall,
                                        maxLines = 1,
                                        overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
                                    )
                                }
                                if (selected) {
                                    Text("正在播放", color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelMedium)
                                }
                            }
                        }
                    }
            }
        }
    }
}

internal fun flattenSeriesEpisodes(seasons: List<com.nowen.video.v2.core.model.SeasonInfo>): List<MediaDetail> =
    seasons
        .sortedWith(compareBy<com.nowen.video.v2.core.model.SeasonInfo> { it.seasonNumber == 0 }.thenBy { it.seasonNumber })
        .flatMap { it.episodes }

internal fun resolveServerResource(baseUrl: String?, path: String?): String? {
    val resource = path?.trim().orEmpty()
    if (resource.isBlank()) return null
    val absolute = runCatching { java.net.URI(resource) }.getOrNull()
    val origin = baseUrl?.trim()?.trimEnd('/').orEmpty()
    if (origin.isBlank()) return null
    val base = runCatching { java.net.URI(origin) }.getOrNull() ?: return null
    if (!base.scheme.equals("http", ignoreCase = true) &&
        !base.scheme.equals("https", ignoreCase = true)
    ) return null
    if (absolute?.isAbsolute == true) {
        val allowedScheme = absolute.scheme.equals(base.scheme, ignoreCase = true)
        val allowedHost = absolute.host.equals(base.host, ignoreCase = true)
        val allowedPort = absolute.port == base.port ||
            (absolute.port == -1 && base.port == -1)
        return resource.takeIf { allowedScheme && allowedHost && allowedPort }
    }
    if (resource.startsWith("//")) return null
    return origin + "/" + resource.trimStart('/')
}

internal fun neighborPlaybackSpeed(current: Float, direction: Int): Float {
    if (direction == 0) {
        return supportedPlaybackSpeeds.minByOrNull { kotlin.math.abs(it - current) } ?: 1f
    }
    return if (direction > 0) {
        supportedPlaybackSpeeds.firstOrNull { it > current } ?: supportedPlaybackSpeeds.last()
    } else {
        supportedPlaybackSpeeds.lastOrNull { it < current } ?: supportedPlaybackSpeeds.first()
    }
}

internal fun playerEpisodeLabel(title: String): String {
    val marker = Regex("\\bS(\\d{1,2})\\s*[:.]?\\s*E(\\d{1,2})\\b", RegexOption.IGNORE_CASE).find(title)
        ?: return title
    val season = marker.groupValues[1].toIntOrNull() ?: 1
    val episode = marker.groupValues[2].toIntOrNull() ?: 0
    val remainder = title.removeRange(marker.range).trim().trimStart('-', '·', ':', ' ')
    val label = if (season == 0) "特别篇 $episode" else "第 $episode 集"
    return label + remainder.takeIf(String::isNotBlank)?.let { " - $it" }.orEmpty()
}

internal fun formatPlaybackTime(positionMs: Long): String {
    val totalSeconds = positionMs.coerceAtLeast(0L) / 1_000L
    val hours = totalSeconds / 3_600L
    val minutes = (totalSeconds % 3_600L) / 60L
    val seconds = totalSeconds % 60L
    return if (hours > 0L) "%d:%02d:%02d".format(hours, minutes, seconds)
    else "%02d:%02d".format(minutes, seconds)
}
