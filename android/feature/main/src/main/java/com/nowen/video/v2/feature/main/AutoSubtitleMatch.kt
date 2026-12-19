package com.nowen.video.v2.feature.main

import com.nowen.video.v2.core.model.OnlineSubtitleResult

internal val autoSubtitleLanguages = listOf("zh-CN", "zh-TW")

/** Match Web's policy: only the server can confirm the release/episode matches. */
internal fun chooseAutoSubtitle(candidates: List<OnlineSubtitleResult>): OnlineSubtitleResult? =
    autoSubtitleLanguages.firstNotNullOfOrNull { language ->
        candidates.asSequence()
            .filter { it.id.isNotBlank() && it.source == "subtitlecat" && it.autoEligible && it.language.equals(language, ignoreCase = true) }
            .maxByOrNull { it.matchScore }
    }
