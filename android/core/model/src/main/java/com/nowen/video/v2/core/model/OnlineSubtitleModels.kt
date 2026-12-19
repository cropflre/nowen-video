package com.nowen.video.v2.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class OnlineSubtitleResult(
    val id: String,
    val title: String = "",
    @SerialName("file_name") val fileName: String = "",
    val language: String = "",
    @SerialName("language_name") val languageName: String = "",
    val format: String = "",
    val source: String = "",
    @SerialName("match_type") val matchType: String = "",
    @SerialName("match_score") val matchScore: Int = 0,
    @SerialName("auto_eligible") val autoEligible: Boolean = false,
)

// Keep nullability in the concrete DTO; Retrofit/JVM type erasure loses it on ApiEnvelope<List<...>?>.
@Serializable
data class OnlineSubtitleSearchResponse(val data: List<OnlineSubtitleResult>? = null)

@Serializable
data class OnlineSubtitleDownloadRequest(
    @SerialName("file_id") val fileId: String,
    val automatic: Boolean = false,
)

@Serializable
data class OnlineSubtitleDownload(
    @SerialName("file_path") val filePath: String,
    @SerialName("file_name") val fileName: String = "",
    val language: String = "",
    val format: String = "",
) {
    fun asTrack() = SubtitleTrack(path = filePath, filename = fileName, title = fileName, language = language, format = format)
}
