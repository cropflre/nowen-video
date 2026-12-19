package com.nowen.video.v2.feature.main

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlin.math.abs

private const val MAX_DELAY_MS = 60_000

@Composable
internal fun SubtitleSyncDialog(delayMs: Int, onChange: (Int) -> Unit, onDismiss: () -> Unit) {
    fun adjust(delta: Int) = onChange((delayMs + delta).coerceIn(-MAX_DELAY_MS, MAX_DELAY_MS))
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("字幕时间同步") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                val magnitude = abs(delayMs)
                val seconds = "${magnitude / 1000}.${(magnitude % 1000) / 100}"
                val position = when {
                    delayMs < 0 -> "提前 $seconds 秒"
                    delayMs > 0 -> "延后 $seconds 秒"
                    else -> "原始时间"
                }
                Text(position, style = MaterialTheme.typography.titleMedium)
                Text("字幕比对白早就点「延后」，比对白晚就点「提前」。", style = MaterialTheme.typography.bodySmall)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TextButton(onClick = { adjust(-1_000) }) { Text("提前 1 秒") }
                    TextButton(onClick = { adjust(1_000) }) { Text("延后 1 秒") }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TextButton(onClick = { adjust(-100) }) { Text("提前 0.1 秒") }
                    TextButton(onClick = { adjust(100) }) { Text("延后 0.1 秒") }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("完成") } },
        dismissButton = { TextButton(onClick = { onChange(0) }, enabled = delayMs != 0) { Text("重置") } },
    )
}
