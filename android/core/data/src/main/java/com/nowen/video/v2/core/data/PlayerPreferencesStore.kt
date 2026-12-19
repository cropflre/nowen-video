package com.nowen.video.v2.core.data

import android.content.Context
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.intPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map

private val Context.playerPreferencesDataStore by preferencesDataStore(name = "nowen_v2_player_preferences")
private val KEY_PLAYBACK_SPEED = floatPreferencesKey("playback_speed")
private val KEY_LONG_PRESS_BOOST_SPEED = floatPreferencesKey("long_press_boost_speed")
private val KEY_RESIZE_MODE = intPreferencesKey("resize_mode")
private val KEY_AUTO_SUBTITLE_DOWNLOAD = booleanPreferencesKey("auto_subtitle_download")
private val KEY_AUTO_PLAY_NEXT = booleanPreferencesKey("auto_play_next")
private val KEY_PICTURE_IN_PICTURE = booleanPreferencesKey("picture_in_picture")
private val KEY_APP_LANGUAGE = stringPreferencesKey("app_language")
private val supportedAppLanguages = setOf("system", "zh-CN", "en")

val supportedPlaybackSpeeds = listOf(
    0.5f,
    0.75f,
    1f,
    1.25f,
    1.5f,
    1.75f,
    2f,
    2.5f,
    3f,
    4f,
    5f,
    6f,
    7f,
    8f,
)
private val supportedPlaybackSpeedSet = supportedPlaybackSpeeds.toSet()
val supportedLongPressBoostSpeeds = listOf(2f, 3f, 4f, 5f, 6f, 7f, 8f)
private val supportedLongPressBoostSpeedSet = supportedLongPressBoostSpeeds.toSet()
private val supportedResizeModes = setOf(0, 1, 2)

data class PlayerPreferences(
    val playbackSpeed: Float = 1f,
    val longPressBoostSpeed: Float = 2f,
    val resizeMode: Int = 0,
    val autoPlayNext: Boolean = true,
    val autoSubtitleDownload: Boolean = false,
    val pictureInPictureEnabled: Boolean = true,
    val appLanguage: String = "system",
)

@Singleton
class PlayerPreferencesStore @Inject constructor(
    @ApplicationContext private val context: Context,
) {
    val preferences: Flow<PlayerPreferences> = context.playerPreferencesDataStore.data
        .catch { error ->
            if (error is IOException) emit(androidx.datastore.preferences.core.emptyPreferences())
            else throw error
        }
        .map { values ->
            PlayerPreferences(
                playbackSpeed = values[KEY_PLAYBACK_SPEED]
                    ?.takeIf(supportedPlaybackSpeedSet::contains)
                    ?: 1f,
                longPressBoostSpeed = values[KEY_LONG_PRESS_BOOST_SPEED]
                    ?.takeIf(supportedLongPressBoostSpeedSet::contains)
                    ?: 2f,
                resizeMode = values[KEY_RESIZE_MODE]
                    ?.takeIf(supportedResizeModes::contains)
                    ?: 0,
                autoPlayNext = values[KEY_AUTO_PLAY_NEXT] ?: true,
                autoSubtitleDownload = values[KEY_AUTO_SUBTITLE_DOWNLOAD] ?: false,
                pictureInPictureEnabled = values[KEY_PICTURE_IN_PICTURE] ?: true,
                appLanguage = values[KEY_APP_LANGUAGE]?.takeIf(supportedAppLanguages::contains) ?: "system",
            )
        }

    suspend fun setPlaybackSpeed(speed: Float) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_PLAYBACK_SPEED] = speed.takeIf(supportedPlaybackSpeedSet::contains) ?: 1f
        }
    }

    suspend fun setLongPressBoostSpeed(speed: Float) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_LONG_PRESS_BOOST_SPEED] = speed.takeIf(supportedLongPressBoostSpeedSet::contains) ?: 2f
        }
    }

    suspend fun setResizeMode(mode: Int) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_RESIZE_MODE] = mode.takeIf(supportedResizeModes::contains) ?: 0
        }
    }

    suspend fun lastExternalSubtitle(accountKey: String, mediaId: String): String? =
        context.playerPreferencesDataStore.data.first()[externalSubtitleKey(accountKey, mediaId)]

    suspend fun rememberExternalSubtitle(accountKey: String, mediaId: String, path: String) {
        context.playerPreferencesDataStore.edit { it[externalSubtitleKey(accountKey, mediaId)] = path }
    }

    private fun externalSubtitleKey(accountKey: String, mediaId: String) =
        stringPreferencesKey("external_subtitle:$accountKey:$mediaId")

    suspend fun setAutoSubtitleDownload(enabled: Boolean) {
        context.playerPreferencesDataStore.edit { it[KEY_AUTO_SUBTITLE_DOWNLOAD] = enabled }
    }

    suspend fun setAutoPlayNext(enabled: Boolean) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_AUTO_PLAY_NEXT] = enabled
        }
    }

    suspend fun setPictureInPictureEnabled(enabled: Boolean) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_PICTURE_IN_PICTURE] = enabled
        }
    }

    suspend fun setAppLanguage(language: String) {
        context.playerPreferencesDataStore.edit { values ->
            values[KEY_APP_LANGUAGE] = language.takeIf(supportedAppLanguages::contains) ?: "system"
        }
    }
}
