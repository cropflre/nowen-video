package com.nowen.video.v2

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Opt-in smoke check for an already authenticated local catalog with recent media. */
@RunWith(AndroidJUnit4::class)
class MobileWebParitySmokeTest {
    @get:Rule val compose = createAndroidComposeRule<MainActivity>()

    @Test
    fun webOrderAndPrimaryDestinationsRemainUsable() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("localCatalog") == "true")
        compose.waitUntil(20_000) { compose.onAllNodesWithText("帮我选一部").fetchSemanticsNodes().isNotEmpty() }
        for (label in listOf("首页", "找片", "片库", "搜索", "想看", "我的")) {
            compose.onNodeWithText(label).assertIsDisplayed()
        }
        compose.onNodeWithTag("nowen-web-parity-home").performScrollToNode(hasText("最近访问的片库"))
        compose.onNodeWithText("最近访问的片库").assertIsDisplayed()
        val home = compose.onNodeWithTag("nowen-web-parity-home")
        home.performScrollToNode(hasTestTag("nowen-home-shelf-最近添加"))
        repeat(3) {
            home.performTouchInput { swipeUp() }
            for (genre in listOf("动画", "喜剧", "冒险", "家庭")) {
                compose.onNodeWithTag("nowen-home-shelf-" + genre).assertDoesNotExist()
            }
        }
        compose.onNodeWithTag("nowen-web-parity-quick-menu").performClick()
        compose.onNodeWithText("观看记录").assertIsDisplayed()
        compose.onNodeWithText("回到顶部").performClick()
        compose.onNodeWithText("帮我选一部").assertIsDisplayed()
        compose.onNodeWithTag("nowen-web-parity-quick-menu").performClick()
        compose.onNodeWithTag("nowen-web-parity-quick-menu").performClick()
        compose.onNodeWithText("找片").performClick()
        compose.onNodeWithText("全部内容").assertIsDisplayed()
        compose.onNodeWithText("搜索").performClick()
        compose.onNodeWithText("输入搜索内容").assertIsDisplayed()
        compose.onNodeWithText("我的").performClick()
        compose.onNodeWithText("离线下载").assertIsDisplayed()
        compose.onNodeWithText("首页").performClick()
    }
}
