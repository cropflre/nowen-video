package com.nowen.video.v2

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.nowen.video.v2.core.designsystem.HillsBottomDock
import com.nowen.video.v2.core.designsystem.HillsPrimaryAction
import com.nowen.video.v2.core.designsystem.HillsTextField
import com.nowen.video.v2.core.designsystem.NowenColors
import com.nowen.video.v2.core.designsystem.NowenTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NowenMobileThemeTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun bothPalettesRetainFieldsActionsAndDockContent() {
        val dark = mutableStateOf(false)
        var background = Color.Unspecified
        compose.setContent {
            NowenTheme(darkTheme = dark.value) {
                background = MaterialTheme.colorScheme.background
                var query by remember { mutableStateOf("") }
                var submitted by remember { mutableStateOf("") }
                Column(Modifier.fillMaxWidth()) {
                    HillsTextField(query, { query = it }, "Search")
                    HillsPrimaryAction("Go", { submitted = query }, Modifier.fillMaxWidth())
                    if (submitted.isNotBlank()) androidx.compose.material3.Text("Found: " + submitted)
                    HillsBottomDock { androidx.compose.material3.Text("Home") }
                }
            }
        }
        compose.onNodeWithText("Home").assertIsDisplayed()
        compose.runOnIdle { assertEquals(NowenColors.LightBackground, background) }
        compose.onNode(hasSetTextAction()).performTextInput("Film")
        compose.onNodeWithText("Go").performClick()
        compose.onNodeWithText("Found: Film").assertIsDisplayed()
        compose.runOnIdle { dark.value = true }
        compose.onNodeWithText("Found: Film").assertIsDisplayed()
        compose.onNodeWithText("Home").assertIsDisplayed()
        compose.runOnIdle { assertEquals(NowenColors.NightBackground, background) }
    }
}
