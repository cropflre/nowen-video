package com.nowen.video.v2.feature.main

data class PlaybackDiagnostics(
    val method: String = "",
    val methodLabel: String = "自动选择",
    val reasonCode: String = "",
    val reason: String = "",
    val fallbackUrl: String = "",
    val fallbackMethod: String = "",
    val fallbackMethodLabel: String = "",
    val usingFallback: Boolean = false,
    val lastError: String = "",
) {
    val fallbackAvailable: Boolean
        get() = fallbackUrl.isNotBlank() && !usingFallback

    val isDirect: Boolean
        get() = method.equals("direct", ignoreCase = true)

    val isRemux: Boolean
        get() = method.equals("remux", ignoreCase = true) || method.equals("smart_remux", ignoreCase = true)
}

internal fun playbackMethodLabel(method: String): String = when (method.lowercase()) {
    "direct" -> "直接播放"
    "remux" -> "无损封装转换"
    "smart_remux" -> "视频直通·音频兼容转换"
    "transcode" -> "兼容转码"
    else -> "自动选择"
}

internal fun shouldAttemptPlaybackFallback(
    errorCode: Int,
    currentUrl: String,
    fallbackUrl: String,
    alreadyUsingFallback: Boolean,
): Boolean {
    if (alreadyUsingFallback || fallbackUrl.isBlank() || fallbackUrl == currentUrl) return false

    // Media3 reserves 2xxx for IO, 3xxx for parsing and 4xxx for decoder errors.
    // These are the failures a server-provided transcode fallback can reasonably recover from.
    return errorCode in 2_000..4_999
}

/** Direct-source failures never request another rendition or switch playback modes. */
internal enum class DirectSourceRecovery { NotDirect, RetrySameSource, ShowFailure }

internal fun directSourceRecovery(
    diagnostics: PlaybackDiagnostics,
    url: String,
    errorCode: Int,
    autoRetryUsed: Boolean,
): DirectSourceRecovery {
    val directPath = url.substringBefore('?').substringBefore('#').trimEnd('/').endsWith("/direct", ignoreCase = true)
    if (!diagnostics.isDirect && !directPath) return DirectSourceRecovery.NotDirect
    if (!autoRetryUsed && errorCode in 2000..2002) return DirectSourceRecovery.RetrySameSource
    return DirectSourceRecovery.ShowFailure
}

internal fun directSourceErrorMessage(errorCode: Int): String = when (errorCode) {
    2000, 2001, 2002 -> "网络连接中断或超时。可以从刚才的位置重试直接播放。"
    2004, 2005, 2006 -> "原片地址不可用或当前账号没有播放权限。"
    in 3000..4999 -> "设备暂时无法解析或解码原片，未自动切换转码。"
    else -> "直接播放失败，未自动切换转码。"
}

internal fun timelineFraction(timeMs: Long, durationMs: Long): Float =
    if (durationMs > 0L) (timeMs.toDouble() / durationMs).coerceIn(0.0, 1.0).toFloat() else 0f
