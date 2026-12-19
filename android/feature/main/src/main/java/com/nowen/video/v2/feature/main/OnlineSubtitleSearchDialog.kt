package com.nowen.video.v2.feature.main

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.nowen.video.v2.core.data.NetworkException
import com.nowen.video.v2.core.data.ServerException
import com.nowen.video.v2.core.data.UnauthorizedException
import com.nowen.video.v2.core.model.OnlineSubtitleResult
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

private val subtitleLanguages = linkedMapOf(
    "zh-CN,zh-TW,en" to "简中・繁中・英语",
    "zh-CN" to "简体中文",
    "zh-TW" to "繁体中文",
    "en" to "英语",
    "ja" to "日语",
    "ko" to "韩语",
)

@Composable
fun OnlineSubtitleSearchDialog(
    onSearch: suspend (language: String, keyword: String) -> List<OnlineSubtitleResult>,
    onDownload: suspend (OnlineSubtitleResult) -> Unit,
    onDismiss: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val focus = LocalFocusManager.current
    val searchCurrent by rememberUpdatedState(onSearch)
    val downloadCurrent by rememberUpdatedState(onDownload)
    val dismissCurrent by rememberUpdatedState(onDismiss)
    var keyword by rememberSaveable { mutableStateOf("") }
    var language by rememberSaveable { mutableStateOf(subtitleLanguages.keys.first()) }
    var languageMenu by remember { mutableStateOf(false) }
    var results by remember { mutableStateOf(emptyList<OnlineSubtitleResult>()) }
    var searching by remember { mutableStateOf(true) }
    var downloading by remember { mutableStateOf<String?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf(false) }
    var searchJob by remember { mutableStateOf<Job?>(null) }

    fun search(newLanguage: String = language) {
        if (downloading != null) return
        searchJob?.cancel()
        focus.clearFocus()
        searching = true
        results = emptyList()
        notice = null
        error = false
        val requestedKeyword = keyword.trim()
        searchJob = scope.launch {
            try {
                results = searchCurrent(newLanguage, requestedKeyword)
                if (results.isEmpty()) {
                    notice = if (requestedKeyword.isEmpty()) "未找到匹配字幕，试试手动输入片名或番号。"
                    else "没有匹配的字幕，换个关键词或语言试试。"
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (failure: Exception) {
                error = true
                notice = onlineSubtitleError(failure, downloading = false)
            }
            searching = false
        }
    }

    fun download(result: OnlineSubtitleResult) {
        if (downloading != null || searching) return
        downloading = result.id
        notice = null
        error = false
        scope.launch {
            try {
                downloadCurrent(result)
                dismissCurrent()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (failure: Exception) {
                error = true
                notice = onlineSubtitleError(failure, downloading = true)
            } finally {
                downloading = null
            }
        }
    }

    LaunchedEffect(Unit) { search() }

    AlertDialog(
        onDismissRequest = { if (downloading == null) onDismiss() },
        title = { Text("在线搜索字幕") },
        text = {
            Column(Modifier.heightIn(max = 440.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        value = keyword,
                        onValueChange = { if (it.length <= 160) keyword = it },
                        modifier = Modifier.weight(1f),
                        singleLine = true,
                        enabled = downloading == null,
                        label = { Text("片名或番号") },
                        placeholder = { Text("留空自动匹配", maxLines = 1) },
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                        keyboardActions = KeyboardActions(onSearch = { search() }),
                    )
                    TextButton(onClick = { search() }, enabled = downloading == null) { Text("搜索") }
                }
                Box {
                    TextButton(onClick = { languageMenu = true }, enabled = downloading == null) {
                        Text("语言：${subtitleLanguages[language]}", maxLines = 1)
                    }
                    DropdownMenu(expanded = languageMenu, onDismissRequest = { languageMenu = false }) {
                        subtitleLanguages.forEach { (code, label) ->
                            DropdownMenuItem(text = { Text(label) }, onClick = {
                                languageMenu = false
                                if (language != code) {
                                    language = code
                                    search(code)
                                }
                            })
                        }
                    }
                }
                if (searching || notice != null) {
                    Text(
                        if (searching) "正在搜索…" else notice.orEmpty(),
                        color = if (error) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                if (results.isNotEmpty()) {
                    LazyColumn(modifier = Modifier.weight(1f, fill = false)) {
                        items(results, key = { it.id }) { result ->
                            Row(
                                Modifier.fillMaxWidth().padding(vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Column(Modifier.weight(1f)) {
                                    Text(
                                        result.title.ifBlank { result.fileName.ifBlank { "未命名字幕" } },
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                    val matchLabel = when (result.matchType) {
                                        "hash" -> "文件匹配"
                                        "filename" -> "文件名匹配"
                                        "episode" -> "集数匹配"
                                        "title" -> "片名匹配，请核对版本"
                                        else -> ""
                                    }
                                    Text(
                                        listOf(result.languageName.ifBlank { result.language }, result.format.uppercase(), result.source, matchLabel)
                                            .filter(String::isNotBlank).joinToString(" · "),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                TextButton(onClick = { download(result) }, enabled = downloading == null) {
                                    Text(if (downloading == result.id) "下载中…" else "下载使用")
                                }
                            }
                            HorizontalDivider()
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss, enabled = downloading == null) { Text("关闭") } },
    )
}

private fun onlineSubtitleError(failure: Exception, downloading: Boolean): String {
    val action = if (downloading) "下载" else "搜索"
    return when (failure) {
        is DownloadedSubtitleLoadException -> "字幕已下载，但读取失败。可重试或换一个字幕版本。"
        is UnauthorizedException -> "登录已失效，请重新登录后再试。"
        is NetworkException -> "网络连接失败，请检查服务端连接后重试。"
        is ServerException -> when (failure.code) {
            403 -> "当前账号没有字幕${action}权限。"
            404 -> "服务端不支持此操作，或当前影片已不可用。"
            429 -> "字幕请求过于频繁，请稍后再试。"
            else -> if (downloading) "字幕下载失败，请换一个结果或稍后重试。"
            else "字幕源暂时不可用，请稍后重试。"
        }
        else -> "字幕${action}失败，请重试。"
    }
}
