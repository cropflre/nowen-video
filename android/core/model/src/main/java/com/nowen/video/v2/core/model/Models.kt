package com.nowen.video.v2.core.model

import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonPrimitive

@Serializable
data class ServerProfile(
    val id: String,
    val name: String,
    val baseUrl: String,
    val lastConnectedAt: Long = 0,
    val serverVersion: String? = null,
    val allowCleartext: Boolean = false,
)

@Serializable
data class UserProfile(
    val id: String,
    val username: String,
    val nickname: String = "",
    val role: String = "user",
    @SerialName("must_change_pwd") val mustChangePassword: Boolean = false,
    @SerialName("child_mode") val childMode: Boolean = false,
)

data class SessionSnapshot(
    val servers: List<ServerProfile> = emptyList(),
    val activeServerId: String? = null,
    val user: UserProfile? = null,
    val token: String? = null,
    val initialized: Boolean = false,
) {
    val activeServer: ServerProfile? get() = servers.firstOrNull { it.id == activeServerId }
    val isAuthenticated: Boolean get() = activeServer != null && user != null && !token.isNullOrBlank()
}

@Serializable
data class LoginRequest(val username: String, val password: String)

@Serializable
data class PasswordChangeRequest(
    @SerialName("old_password") val oldPassword: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class TokenResponse(
    val token: String,
    @SerialName("expires_at") val expiresAt: Long = 0,
    val user: UserProfile,
    @SerialName("must_change_password") val mustChangePassword: Boolean = false,
)

@Serializable
data class PasswordChangeResponse(val message: String = "", val data: TokenResponse? = null)

@Serializable
data class ApiEnvelope<T>(val data: T)

@Serializable
data class InitStatusEnvelope(val data: InitStatus)

@Serializable
data class InitStatus(
    val initialized: Boolean = true,
    @SerialName("registration_open") val registrationOpen: Boolean = false,
    @SerialName("invite_required") val inviteRequired: Boolean = false,
    @SerialName("server_name") val serverName: String = "Nowen Video",
    val version: String = "",
)

@Serializable
data class LibrarySummary(
    val id: String,
    val name: String,
    val type: String = "",
    @SerialName("media_count") val mediaCount: Int = 0,
)

/**
 * 首页、搜索、推荐和续播共用的轻量媒体模型。
 * Android 与 Web 移动端共用同一批接口，因此保留 Hero / 横向媒体栏实际需要的信息。
 */
@Serializable(with = MediaCardSerializer::class)
data class MediaCard(
    val id: String = "",
    val title: String = "",
    val name: String = "",
    val originalTitle: String = "",
    val overview: String = "",
    val type: String = "",
    val year: Int? = null,
    val poster: String? = null,
    val posterUrl: String? = null,
    val posterPath: String? = null,
    val backdropUrl: String? = null,
    val backdropPath: String? = null,
    val rating: Double = 0.0,
    val runtime: Int = 0,
    val duration: Double = 0.0,
    val genres: String = "",
    val resolution: String = "",
    val videoCodec: String = "",
    @SerialName("episode_count") val episodeCount: Int = 0,
    val episodeTitle: String = "",
    val seasonNumber: Int = 0,
    val episodeNumber: Int = 0,
    val progress: Double = 0.0,
    val progressPercent: Double = 0.0,
    val mediaId: String? = null,
    val watchPosition: Double = 0.0,
    val watchDuration: Double = 0.0,
) {
    val displayTitle: String get() = title.ifBlank { name.ifBlank { "未命名媒体" } }
    val resolvedId: String get() = mediaId?.takeIf { it.isNotBlank() } ?: id
    val isSeries: Boolean get() = type.equals("series", ignoreCase = true)

    val resolvedPoster: String?
        get() {
            val targetId = resolvedId.takeIf(String::isNotBlank)
            if (targetId != null) {
                return if (isSeries) "/api/series/$targetId/poster" else "/api/media/$targetId/poster"
            }
            return posterUrl ?: posterPath ?: poster
        }

    val resolvedBackdrop: String?
        get() {
            if (backdropUrl.isNullOrBlank() && backdropPath.isNullOrBlank()) return null
            val targetId = resolvedId.takeIf(String::isNotBlank)
            if (targetId != null) {
                return if (isSeries) "/api/series/$targetId/backdrop" else "/api/media/$targetId/backdrop"
            }
            return backdropUrl ?: backdropPath
        }

    val normalizedProgress: Float get() = when {
        watchDuration > 0 -> (watchPosition / watchDuration).toFloat()
        progressPercent > 1 -> (progressPercent / 100).toFloat()
        progress > 1 -> (progress / 100).toFloat()
        progressPercent > 0 -> progressPercent.toFloat()
        else -> progress.toFloat()
    }.coerceIn(0f, 1f)
}

@Serializable
private data class MediaCardPayload(
    val id: String = "",
    val title: String = "",
    val name: String = "",
    @SerialName("orig_title") val originalTitle: String = "",
    val overview: String = "",
    val type: String = "",
    @SerialName("media_type") val mediaType: String = "",
    val year: Int? = null,
    val poster: String? = null,
    @SerialName("poster_url") val posterUrl: String? = null,
    @SerialName("poster_path") val posterPath: String? = null,
    @SerialName("backdrop_url") val backdropUrl: String? = null,
    @SerialName("backdrop_path") val backdropPath: String? = null,
    val rating: Double = 0.0,
    val runtime: Int = 0,
    val duration: Double = 0.0,
    val genres: String = "",
    val resolution: String = "",
    @SerialName("video_codec") val videoCodec: String = "",
    @SerialName("episode_count") val episodeCount: Int = 0,
    @SerialName("episode_title") val episodeTitle: String = "",
    @SerialName("season_num") val seasonNumber: Int = 0,
    @SerialName("episode_num") val episodeNumber: Int = 0,
    val progress: Double = 0.0,
    @SerialName("progress_percent") val progressPercent: Double = 0.0,
    @SerialName("media_id") val mediaId: String? = null,
)

object MediaCardSerializer : KSerializer<MediaCard> {
    override val descriptor: SerialDescriptor = MediaCardPayload.serializer().descriptor

    override fun deserialize(decoder: Decoder): MediaCard {
        val jsonDecoder = decoder as? JsonDecoder
            ?: error("MediaCard 仅支持 JSON 反序列化")
        val root = jsonDecoder.decodeJsonElement() as? JsonObject
            ?: return MediaCard()
        val nestedMedia = root["media"] as? JsonObject
        val nestedSeries = root["series"] as? JsonObject
        val outerType = root["type"]?.jsonPrimitive?.content.orEmpty()
        val payloadObject = when {
            outerType.equals("series", ignoreCase = true) -> nestedSeries ?: root
            outerType.equals("movie", ignoreCase = true) -> nestedMedia ?: root
            nestedSeries != null -> nestedSeries
            nestedMedia != null -> nestedMedia
            else -> root
        }
        val payload = jsonDecoder.json.decodeFromJsonElement(MediaCardPayload.serializer(), payloadObject)

        val outerPosition = root.doubleValue("position")
        val outerDuration = root.doubleValue("duration")
        val outerMediaId = root["media_id"]?.jsonPrimitive?.content
        val inferredType = when {
            outerType.isNotBlank() -> outerType
            nestedSeries != null -> "series"
            nestedMedia != null -> payload.type.ifBlank { payload.mediaType.ifBlank { "media" } }
            else -> payload.type.ifBlank { payload.mediaType }
        }

        return MediaCard(
            id = payload.id,
            title = payload.title,
            name = payload.name,
            originalTitle = payload.originalTitle,
            overview = payload.overview,
            type = inferredType,
            year = payload.year,
            poster = payload.poster,
            posterUrl = payload.posterUrl,
            posterPath = payload.posterPath,
            backdropUrl = payload.backdropUrl,
            backdropPath = payload.backdropPath,
            rating = payload.rating,
            runtime = payload.runtime,
            duration = payload.duration,
            genres = payload.genres,
            resolution = payload.resolution,
            videoCodec = payload.videoCodec,
            episodeCount = payload.episodeCount,
            episodeTitle = payload.episodeTitle,
            seasonNumber = payload.seasonNumber,
            episodeNumber = payload.episodeNumber,
            progress = payload.progress,
            progressPercent = payload.progressPercent,
            mediaId = payload.mediaId ?: outerMediaId,
            watchPosition = outerPosition,
            watchDuration = outerDuration,
        )
    }

    override fun serialize(encoder: Encoder, value: MediaCard) {
        val jsonEncoder = encoder as? JsonEncoder
            ?: error("MediaCard 仅支持 JSON 序列化")
        val payload = MediaCardPayload(
            id = value.id,
            title = value.title,
            name = value.name,
            originalTitle = value.originalTitle,
            overview = value.overview,
            type = value.type,
            year = value.year,
            poster = value.poster,
            posterUrl = value.posterUrl,
            posterPath = value.posterPath,
            backdropUrl = value.backdropUrl,
            backdropPath = value.backdropPath,
            rating = value.rating,
            runtime = value.runtime,
            duration = value.duration,
            genres = value.genres,
            resolution = value.resolution,
            videoCodec = value.videoCodec,
            episodeCount = value.episodeCount,
            episodeTitle = value.episodeTitle,
            seasonNumber = value.seasonNumber,
            episodeNumber = value.episodeNumber,
            progress = value.progress,
            progressPercent = value.progressPercent,
            mediaId = value.mediaId,
        )
        jsonEncoder.encodeJsonElement(
            jsonEncoder.json.encodeToJsonElement(MediaCardPayload.serializer(), payload),
        )
    }
}

private fun JsonObject.doubleValue(name: String): Double =
    this[name]?.jsonPrimitive?.doubleOrNull ?: 0.0

data class HomeContent(
    val libraries: List<LibrarySummary> = emptyList(),
    val continueWatching: List<MediaCard> = emptyList(),
    val recent: List<MediaCard> = emptyList(),
)
