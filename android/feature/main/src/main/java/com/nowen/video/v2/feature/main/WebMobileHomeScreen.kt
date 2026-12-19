package com.nowen.video.v2.feature.main

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.LocalFireDepartment
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import coil.compose.AsyncImage
import com.nowen.video.v2.core.designsystem.HillsPressable
import com.nowen.video.v2.core.designsystem.HillsPrimaryAction
import com.nowen.video.v2.core.designsystem.HillsState
import com.nowen.video.v2.core.model.MediaCard
import kotlin.math.roundToInt

private const val WEB_MOBILE_HERO_SWIPE_THRESHOLD = 54f

/** Android 首页与当前 Web 移动端共享同一视觉层级。 */
@Composable
fun WebMobileHomeScreen(
    modifier: Modifier = Modifier,
    listState: LazyListState = rememberLazyListState(),
    onMediaClick: (MediaCard) -> Unit,
    onPlay: (String) -> Unit,
    onLibraryClick: () -> Unit,
    onLibraryHub: () -> Unit,
    onHistoryClick: () -> Unit = {},
    recentLibraryId: String = "",
    onRecentLibrary: () -> Unit = {},

    viewModel: HomeViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsState()
    val session by viewModel.store.snapshot.collectAsState()
    val baseUrl = session.activeServer?.baseUrl
    val recentLibrary = state.content.libraries.firstOrNull { it.id == recentLibraryId }

    LazyColumn(
        state = listState,
        modifier = modifier.fillMaxSize().testTag("nowen-web-parity-home"),
        contentPadding = PaddingValues(top = 10.dp, bottom = 22.dp),
        verticalArrangement = Arrangement.spacedBy(17.dp),
    ) {
        if (state.loading) {
            item {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(18.dp),
                    color = MaterialTheme.colorScheme.surface,
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                ) {
                    Column(Modifier.padding(16.dp)) {
                        LinearProgressIndicator(Modifier.fillMaxWidth())
                        Spacer(Modifier.height(10.dp))
                        Text("正在同步首页内容", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 12.sp)
                    }
                }
            }
        }

        state.error?.let { message ->
            item { HillsState("暂时无法加载", message, "重试", viewModel::refresh) }
        }

        if (!state.content.isEmpty) {
            item {
                val name = session.user?.let { it.nickname.ifBlank { it.username } }.orEmpty()
                WebMobileWelcome(name) { (state.content.recent.ifEmpty { state.content.heroItems })
                    .randomOrNull()?.let(onMediaClick) }
            }
        }

        if (state.content.continueWatching.isNotEmpty()) {
            item {
                WebMobileSectionSurface {
                    WebMobileSectionHeader(
                        title = "继续观看",
                        action = "查看全部",
                        leading = { Icon(Icons.Default.History, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(16.dp)) },
                        onAction = onHistoryClick,
                    )
                    Spacer(Modifier.height(10.dp))
                    BoxWithConstraints(Modifier.fillMaxWidth()) {
                        val cardWidth = twoAcrossWidth(maxWidth)
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            items(state.content.continueWatching, key = { "continue-${it.resolvedId}" }) { media ->
                                WebMobileLandscapeCard(
                                    media = media,
                                    imageUrl = webMobileArtwork(baseUrl, media, preferBackdrop = true),
                                    width = cardWidth,
                                    progress = media.normalizedProgress,
                                    onClick = { onPlay(media.resolvedId) },
                                )
                            }
                        }
                    }
                }
            }
        }

        if (state.content.heroItems.isNotEmpty()) {
            item {
                WebMobileSectionSurface {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
                        Box(Modifier.size(28.dp).background(MaterialTheme.colorScheme.secondary.copy(alpha = .16f), RoundedCornerShape(9.dp)), contentAlignment = Alignment.Center) {
                            Icon(Icons.Default.LocalFireDepartment, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.secondary)
                        }
                        Text("今天可以看", style = MaterialTheme.typography.titleMedium)
                    }
                    Spacer(Modifier.height(14.dp))
                    WebMobileHero(
                        items = state.content.heroItems,
                        recommendedIds = state.content.recommendations.map(MediaCard::resolvedId).toSet(),
                        baseUrl = baseUrl,
                        onPlay = onPlay,
                        onMediaClick = onMediaClick,
                    )
                }
            }
        }
        if (state.content.libraries.isNotEmpty()) item {
            WebMobileSectionSurface {
                WebMobileSectionHeader("最近访问的片库", "查看全部片库", onLibraryHub,
                    leading = { Icon(Icons.Default.History, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary) })
                if (recentLibrary == null) {
                    Text("打开一个片库后，它会显示在这里。", color = MaterialTheme.colorScheme.onSurfaceVariant,
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 8.dp))
                } else {
                    TextButton(onClick = onRecentLibrary) { Text(recentLibrary.name) }
                }
            }
        }

        if (state.content.recent.isNotEmpty()) {
            item {
                WebMobilePosterShelf(
                    title = "最近添加",
                    items = state.content.recent,
                    baseUrl = baseUrl,
                    onMore = onLibraryClick,
                    onMediaClick = onMediaClick,
                )
            }
        }

        if (!state.loading && "继续观看" in state.content.unavailableSections) item {
            WebMobileSectionSurface {
                HillsState("续播记录暂时无法加载", "其他首页内容不受影响。", "重试", viewModel::refresh)
            }
        }
        if (!state.loading && state.error == null && state.content.isEmpty) {
            item {
                if ("最近添加" in state.content.unavailableSections || "片库" in state.content.unavailableSections) {
                    HillsState("暂时无法加载", "请检查连接后重试。", "重试", viewModel::refresh)
                } else {
                    HillsState("暂无内容", "添加媒体后，这里会自动生成你的媒体首页。")
                }
            }
        }
    }
}

@Composable
private fun WebMobileWelcome(name: String, onPick: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    val hour = remember { java.util.Calendar.getInstance().get(java.util.Calendar.HOUR_OF_DAY) }
    val (tag, line) = when (hour) {
        in 0..5 -> "午夜限定" to "夜深安静，适合独享一场好梦般的电影"
        in 6..11 -> "早安放映" to "给今天挑一部想看的好片"
        in 12..17 -> "午后放映" to "在忙碌之间，留一段光影时光"
        else -> "晚间放映" to "今晚放松一下，给自己放一场好电影"
    }
    Surface(Modifier.fillMaxWidth().padding(horizontal = 14.dp),
        color = colors.surface, shape = RoundedCornerShape(20.dp),
        border = BorderStroke(1.dp, colors.outlineVariant), shadowElevation = 3.dp) {
        Column(Modifier.background(Brush.linearGradient(listOf(colors.primaryContainer, colors.surface)))
            .padding(horizontal = 15.dp, vertical = 13.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(Icons.Default.LocalFireDepartment, null, Modifier.size(14.dp), tint = colors.secondary)
                Text(listOf(tag, "Hi, " + name).filterNot { it == "Hi, " }.joinToString("  ·  "), style = MaterialTheme.typography.labelSmall)
            }
            Text(line, fontFamily = FontFamily.Serif, fontSize = 16.sp, lineHeight = 22.sp, color = colors.onSurface)
            FilledTonalButton(onClick = onPick, colors = ButtonDefaults.filledTonalButtonColors(containerColor = colors.surface, contentColor = colors.onSurface)) {
                Icon(Icons.Default.AutoAwesome, null, Modifier.size(15.dp), tint = colors.primary)
                Spacer(Modifier.width(6.dp)); Text("帮我选一部")
            }
        }
    }
}

@Composable
private fun WebMobileHero(
    items: List<MediaCard>,
    recommendedIds: Set<String>,
    baseUrl: String?,
    onPlay: (String) -> Unit,
    onMediaClick: (MediaCard) -> Unit,
) {
    var index by remember(items.map(MediaCard::resolvedId)) { mutableIntStateOf(0) }
    val selected = index.coerceIn(0, items.lastIndex)
    val item = items[selected]
    val colors = MaterialTheme.colorScheme
    val image = webMobileArtwork(baseUrl, item, preferBackdrop = true)
    var artFailed by remember(image) { mutableStateOf(false) }
    val hasArt = image != null && !artFailed
    val ink = if (hasArt) Color.White else colors.onSurface
    val height = (LocalConfiguration.current.screenHeightDp * if (hasArt) .48f else .34f).dp
        .coerceIn(if (hasArt) 300.dp else 232.dp, if (hasArt) 410.dp else 310.dp)
    Surface(
        Modifier.fillMaxWidth().heightIn(min = height)
            .pointerInput(items.size, selected) {
                var drag = 0f
                detectHorizontalDragGestures(onDragStart = { drag = 0f },
                    onHorizontalDrag = { _, amount -> drag += amount },
                    onDragEnd = {
                        if (items.size > 1 && kotlin.math.abs(drag) > WEB_MOBILE_HERO_SWIPE_THRESHOLD.dp.toPx()) {
                            index = (selected + if (drag < 0) 1 else items.size - 1) % items.size
                        }
                    })
            },
        color = colors.surface, shape = RoundedCornerShape(20.dp),
        border = BorderStroke(1.dp, colors.outlineVariant), shadowElevation = 3.dp,
    ) {
        Box(Modifier.fillMaxWidth().heightIn(min = height).background(
            Brush.linearGradient(listOf(colors.primaryContainer, colors.surface, colors.surfaceVariant))
        )) {
            if (hasArt) {
                AsyncImage(image, null, Modifier.matchParentSize(), contentScale = ContentScale.Crop,
                    onError = { artFailed = true })
                Box(Modifier.matchParentSize().background(Brush.verticalGradient(
                    0f to Color(0x24090A10), .42f to Color(0x1A090A10), 1f to Color(0xFA090A10))))
            }
            Column(
                Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 85.dp, bottom = 15.dp),
                verticalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                Text(if (item.resolvedId in recommendedIds) "为你推荐" else "最近添加",
                    Modifier.background(if (hasArt) Color(0xA3322864) else colors.primaryContainer, RoundedCornerShape(7.dp))
                        .padding(horizontal = 6.dp, vertical = 3.dp),
                    color = if (hasArt) Color.White else colors.onPrimaryContainer, style = MaterialTheme.typography.labelSmall)
                Text(item.displayTitle, color = ink, fontSize = 23.sp, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val metadata = listOfNotNull(item.year?.toString(), item.genres.substringBefore(',').takeIf { it.isNotBlank() }).joinToString("  ·  ")
                if (metadata.isNotBlank()) Text(metadata, color = ink.copy(alpha = .82f), style = MaterialTheme.typography.bodySmall, maxLines = 1)
                HillsPrimaryAction(
                    label = when { item.isSeries -> "查看剧集"; item.normalizedProgress > 0f -> "继续播放"; else -> "立即播放" },
                    onClick = { if (item.isSeries) onMediaClick(item) else onPlay(item.resolvedId) },
                    modifier = Modifier.width(106.dp),
                )
                if (items.size > 1) {
                    Row(Modifier.align(Alignment.CenterHorizontally)) {
                        items.indices.forEach { dot ->
                            HillsPressable(onClick = { index = dot }, modifier = Modifier.size(35.dp)) {
                                Box(Modifier.align(Alignment.Center).size(if (dot == selected) 16.dp else 6.dp, 6.dp)
                                    .background(if (hasArt) Color.White.copy(alpha = if (dot == selected) 1f else .45f)
                                        else colors.primary.copy(alpha = if (dot == selected) 1f else .35f), CircleShape))
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun WebMobileSectionSurface(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp),
        content = content,
    )
}

@Composable
private fun WebMobileSectionHeader(
    title: String,
    action: String,
    onAction: () -> Unit,
    leading: (@Composable () -> Unit)? = null,
) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier
                .width(4.dp)
                .height(22.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(MaterialTheme.colorScheme.primary),
        )
        Spacer(Modifier.width(9.dp))
        if (leading != null) {
            leading()
            Spacer(Modifier.width(5.dp))
        }
        Text(
            title,
            modifier = Modifier.weight(1f),
            fontSize = 16.sp,
            lineHeight = 20.sp,
            fontWeight = FontWeight.Bold,
            color = MaterialTheme.colorScheme.onSurface,
        )
        TextButton(onClick = onAction, contentPadding = PaddingValues(horizontal = 3.dp, vertical = 0.dp)) {
            Text(action, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
            Icon(Icons.Default.ChevronRight, null, modifier = Modifier.size(15.dp))
        }
    }
}

@Composable
private fun WebMobileLandscapeCard(
    media: MediaCard,
    imageUrl: String?,
    width: Dp,
    progress: Float? = null,
    onClick: () -> Unit,
) {
    Column(modifier = Modifier.width(width)) {
        Surface(
            onClick = onClick,
            modifier = Modifier.fillMaxWidth().aspectRatio(16f / 9f),
            shape = RoundedCornerShape(10.dp),
            color = MaterialTheme.colorScheme.surfaceVariant,
            tonalElevation = 0.dp,
        ) {
            Box {
                AsyncImage(
                    model = imageUrl,
                    contentDescription = media.displayTitle,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
                Surface(
                    modifier = Modifier.align(Alignment.Center),
                    shape = CircleShape,
                    color = Color.Black.copy(alpha = 0.52f),
                    contentColor = Color.White,
                ) {
                    Icon(Icons.Default.PlayArrow, null, modifier = Modifier.padding(8.dp).size(17.dp))
                }
                progress?.takeIf { it > 0f }?.let { value ->
                    LinearProgressIndicator(
                        progress = { value },
                        modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(3.dp),
                        color = MaterialTheme.colorScheme.primary,
                        trackColor = Color.White.copy(alpha = 0.18f),
                    )
                }
            }
        }
        Spacer(Modifier.height(6.dp))
        Text(media.displayTitle, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.SemiBold)
        val meta = if (progress != null) {
            "已观看 ${(media.normalizedProgress * 100).roundToInt()}%"
        } else {
            listOfNotNull(
                media.year?.takeIf { it > 0 }?.toString(),
                media.rating.takeIf { it > 0 }?.let { "★ %.1f".format(it) },
            ).joinToString(" · ")
        }
        if (meta.isNotBlank()) {
            Text(meta, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun WebMobilePosterShelf(
    title: String,
    items: List<MediaCard>,
    baseUrl: String?,
    onMore: () -> Unit,
    onMediaClick: (MediaCard) -> Unit,
) {
    WebMobileSectionSurface(modifier = Modifier.testTag("nowen-home-shelf-" + title)) {
        WebMobileSectionHeader(title = title, action = "更多", onAction = onMore)
        Spacer(Modifier.height(10.dp))
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val cardWidth = threeAcrossWidth(maxWidth)
            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                items(items.take(16), key = { "$title-${it.resolvedId}" }) { media ->
                    WebMobilePosterCard(
                        media = media,
                        imageUrl = webMobileArtwork(baseUrl, media, preferBackdrop = false),
                        width = cardWidth,
                        onClick = { onMediaClick(media) },
                    )
                }
            }
        }
    }
}

@Composable
private fun WebMobilePosterCard(
    media: MediaCard,
    imageUrl: String?,
    width: Dp,
    onClick: () -> Unit,
) {
    Column(modifier = Modifier.width(width)) {
        Surface(
            onClick = onClick,
            modifier = Modifier.fillMaxWidth().aspectRatio(2f / 3f),
            shape = RoundedCornerShape(9.dp),
            color = MaterialTheme.colorScheme.surfaceVariant,
            tonalElevation = 0.dp,
        ) {
            Box {
                AsyncImage(
                    model = imageUrl,
                    contentDescription = media.displayTitle,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
                if (media.resolution.isNotBlank()) {
                    Surface(
                        modifier = Modifier.align(Alignment.TopEnd).padding(5.dp),
                        shape = RoundedCornerShape(6.dp),
                        color = Color.Black.copy(alpha = 0.60f),
                        contentColor = Color.White,
                    ) {
                        Text(media.resolution, modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp), fontSize = 9.sp)
                    }
                }
            }
        }
        Spacer(Modifier.height(5.dp))
        Text(media.displayTitle, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 11.sp, lineHeight = 14.sp, fontWeight = FontWeight.SemiBold)
        val meta = listOfNotNull(
            media.year?.takeIf { it > 0 }?.toString(),
            media.rating.takeIf { it > 0 }?.let { "★ %.1f".format(it) },
        ).joinToString(" · ")
        if (meta.isNotBlank()) {
            Text(meta, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 9.sp, lineHeight = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

private fun twoAcrossWidth(available: Dp): Dp = (available - 10.dp) / 2
private fun threeAcrossWidth(available: Dp): Dp = (available - 20.dp) / 3

private fun webMobileArtwork(baseUrl: String?, media: MediaCard, preferBackdrop: Boolean): String? {
    val path = if (preferBackdrop) media.resolvedBackdrop ?: media.resolvedPoster else media.resolvedPoster
    return resolveImage(baseUrl, path)
}
