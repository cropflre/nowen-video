package com.nowen.video.v2

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.nowen.video.v2.core.designsystem.NowenTheme
import com.nowen.video.v2.core.model.OnlineSubtitleResult
import com.nowen.video.v2.feature.main.OnlineSubtitleSearchDialog
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class OnlineSubtitleSearchTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun autoSearchCanChangeLanguageAndManuallySearchBeforeDownloading() {
        val requests = mutableListOf<Pair<String, String>>()
        val downloads = mutableListOf<String>()
        compose.setContent {
            NowenTheme(darkTheme = true, atmosphere = false) {
                var open by remember { mutableStateOf(true) }
                if (open) {
                    OnlineSubtitleSearchDialog(
                        onSearch = { language, query ->
                            requests.add(language to query)
                            if (query.isBlank()) emptyList() else listOf(OnlineSubtitleResult(
                                id = "fixture-id", title = "测试片源 S01E02", languageName = "日语",
                                format = "srt", source = "Fixture", matchType = "title",
                            ))
                        },
                        onDownload = { candidate ->
                            downloads.add(candidate.id)
                            if (downloads.size == 1) throw IllegalStateException("模拟失败")
                        },
                        onDismiss = { open = false },
                    )
                }
            }
        }
        compose.onNodeWithText("未找到匹配字幕，试试手动输入片名或番号。").assertIsDisplayed()
        compose.onNodeWithText("语言：简中・繁中・英语").performClick()
        compose.onNodeWithText("日语").performClick()
        compose.onNodeWithText("片名或番号").performTextInput("S01E02")
        compose.onNodeWithText("搜索").performClick()
        compose.onNodeWithText("测试片源 S01E02").assertIsDisplayed()
        compose.onNodeWithText("下载使用").performClick()
        compose.onNodeWithText("字幕下载失败，请重试。").assertIsDisplayed()
        compose.onNodeWithText("下载使用").performClick()
        compose.waitUntil { compose.onAllNodesWithText("在线搜索字幕").fetchSemanticsNodes().isEmpty() }
        compose.runOnIdle {
            assertEquals(listOf("zh-CN,zh-TW,en" to "", "ja" to "", "ja" to "S01E02"), requests)
            assertEquals(listOf("fixture-id", "fixture-id"), downloads)
        }
    }
}
