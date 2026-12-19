package com.nowen.video.v2.feature.main

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.nowen.video.v2.core.designsystem.HillsPressable
import com.nowen.video.v2.core.designsystem.HillsState
import com.nowen.video.v2.core.designsystem.NowenIdentityIcon
import com.nowen.video.v2.core.model.LibrarySummary

@Composable
internal fun MobileWebToolbar(dark: Boolean, onHome: () -> Unit, onSearch: () -> Unit, onToggleTheme: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    val buttonShape = RoundedCornerShape(14.dp)
    Row(
        Modifier.fillMaxWidth().background(colors.surface.copy(alpha = .96f))
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Top))
            .height(58.dp).padding(horizontal = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        HillsPressable(onClick = onHome, role = Role.Button, modifier = Modifier.size(44.dp).clip(buttonShape)) {
            NowenIdentityIcon(Modifier.fillMaxSize())
        }
        HillsPressable(
            onClick = onSearch,
            role = Role.Button,
            modifier = Modifier.weight(1f).height(44.dp).clip(RoundedCornerShape(24.dp))
                .background(colors.surfaceVariant).border(1.dp, colors.outlineVariant, RoundedCornerShape(24.dp)),
        ) {
            Row(Modifier.align(Alignment.CenterStart).padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Search, null, Modifier.size(16.dp), tint = colors.onSurfaceVariant)
                Spacer(Modifier.width(8.dp))
                Text("搜部好片、演员或剧集...", maxLines = 1, overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
            }
        }
        HillsPressable(onClick = onToggleTheme, role = Role.Button, modifier = Modifier.size(44.dp).clip(buttonShape)
            .background(colors.primaryContainer).border(1.dp, colors.outlineVariant, buttonShape)) {
            Icon(if (dark) Icons.Outlined.LightMode else Icons.Outlined.DarkMode,
                if (dark) "切换到晴空白昼主题" else "切换到深空星云主题",
                Modifier.size(18.dp).align(Alignment.Center), tint = colors.onPrimaryContainer)
        }
    }
}

@Composable
internal fun MobileWebLibraryHub(onOpen: (LibrarySummary) -> Unit, onBrowseAll: () -> Unit, viewModel: LibraryViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()
    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(14.dp, 16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            Text("片库", style = MaterialTheme.typography.headlineMedium)
            Text("按片库浏览本地媒体，每个片库都有自己的内容和合集。", color = MaterialTheme.colorScheme.onSurfaceVariant,
                style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 4.dp))
            OutlinedButton(onClick = onBrowseAll, modifier = Modifier.padding(top = 6.dp)) {
                Icon(Icons.Outlined.Search, null, Modifier.size(15.dp))
                Spacer(Modifier.width(6.dp)); Text("跨库找片")
            }
        }
        if (state.librariesLoading) {
            item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
        } else if (state.librariesError != null) {
            item { HillsState("片库加载失败", state.librariesError.orEmpty(), "重试", viewModel::refreshLibraries) }
        } else if (state.libraries.isEmpty()) {
            item { HillsState("暂无片库", "在服务器添加媒体库后即可浏览。") }
        }
        items(state.libraries, key = LibrarySummary::id) { entry ->
            val colors = MaterialTheme.colorScheme
            val (icon, tint) = when (entry.type) {
                "movie" -> Icons.Outlined.Movie to colors.primary
                "tvshow" -> Icons.Outlined.Tv to colors.tertiary
                else -> Icons.Outlined.GridView to colors.secondary
            }
            MobileWebActionCard(entry.name, "${entry.mediaCount} 部", icon, tint) { onOpen(entry) }
        }
    }
}

@Composable
internal fun MobileWebProfile(
    username: String,
    onHistory: () -> Unit,
    onDownloads: () -> Unit,
    onFavorites: () -> Unit,
    onSettings: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 14.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Surface(
            Modifier.fillMaxWidth(), color = colors.primaryContainer, shape = RoundedCornerShape(20.dp),
            border = androidx.compose.foundation.BorderStroke(1.dp, colors.outlineVariant),
        ) {
            Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                NowenIdentityIcon(Modifier.size(44.dp))
                Column {
                    Text(username.ifBlank { "我的" }, color = colors.onPrimaryContainer, style = MaterialTheme.typography.titleLarge)
                    Text("我的观影空间", color = colors.onPrimaryContainer, style = MaterialTheme.typography.bodySmall)
                }
            }
        }
        Text("观影管理", style = MaterialTheme.typography.titleMedium)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            MobileWebActionCard("观看记录", "接着上次的进度继续看", Icons.Outlined.History, colors.tertiary, Modifier.weight(1f), onHistory)
            MobileWebActionCard("想看", "回看收藏的作品", Icons.Outlined.FavoriteBorder, colors.primary, Modifier.weight(1f), onFavorites)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            MobileWebActionCard("离线下载", "管理本机媒体与空间", Icons.Outlined.CloudDownload, colors.tertiary, Modifier.weight(1f), onDownloads)
            MobileWebActionCard("设置", "调整播放、语言与账号", Icons.Outlined.Settings, colors.primary, Modifier.weight(1f), onSettings)
        }
    }
}

@Composable
internal fun MobileWebQuickMenu(
    modifier: Modifier,
    dark: Boolean,
    child: Boolean,
    onToggleTheme: () -> Unit,
    onHistory: () -> Unit,
    onCollections: () -> Unit,
    onSettings: () -> Unit,
    onScrollTop: (() -> Unit)? = null,
) {
    val colors = MaterialTheme.colorScheme
    Surface(
        modifier.padding(horizontal = 12.dp).widthIn(max = 420.dp).fillMaxWidth(),
        shape = RoundedCornerShape(24.dp), color = colors.surface,
        border = androidx.compose.foundation.BorderStroke(1.dp, colors.outlineVariant),
        shadowElevation = 10.dp,
    ) {
        Column(Modifier.heightIn(max = (LocalConfiguration.current.screenHeightDp.dp * .59f).coerceIn(180.dp, 420.dp)).verticalScroll(rememberScrollState()).padding(7.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp)) {
            MobileWebActionCard(if (dark) "晴空白昼" else "深空星云",
                if (dark) "切换清爽纸感日间主题" else "切换沉浸星云深色主题",
                if (dark) Icons.Outlined.LightMode else Icons.Outlined.DarkMode, colors.secondary, onClick = onToggleTheme)
            MobileWebActionCard("观看记录", "接着上次的进度继续看", Icons.Outlined.History, colors.tertiary, onClick = onHistory)
            if (!child) {
                MobileWebActionCard("精选合集", "按系列浏览完整电影合集", Icons.Outlined.Collections, colors.tertiary, onClick = onCollections)
            }
            MobileWebActionCard("设置", "打开应用设置", Icons.Outlined.Settings, colors.primary, onClick = onSettings)
            if (onScrollTop != null) MobileWebActionCard("回到顶部", "回到页面最上方", Icons.Outlined.ArrowUpward, colors.tertiary, onClick = onScrollTop)
        }
    }
}

@Composable
internal fun MobileWebActionCard(
    title: String,
    description: String,
    icon: ImageVector,
    tint: Color,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val shape = RoundedCornerShape(16.dp)
    HillsPressable(
        onClick = onClick, role = Role.Button,
        modifier = modifier.fillMaxWidth().heightIn(min = 55.dp).clip(shape)
            .background(Brush.linearGradient(listOf(tint.copy(alpha = .10f), colors.surface)))
            .border(1.dp, colors.outlineVariant, shape),
    ) {
        Row(Modifier.align(Alignment.CenterStart).padding(9.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(32.dp).background(tint.copy(alpha = .14f), RoundedCornerShape(11.dp)),
                contentAlignment = Alignment.Center) { Icon(icon, null, Modifier.size(17.dp), tint) }
            Column(Modifier.weight(1f).padding(start = 8.dp)) {
                Text(title, color = colors.onSurface, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(description, color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}
