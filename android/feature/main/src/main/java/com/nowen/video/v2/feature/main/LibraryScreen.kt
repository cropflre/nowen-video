package com.nowen.video.v2.feature.main

import kotlinx.coroutines.delay
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.DropdownMenu
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.items as lazyItems
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.FilterList
import androidx.compose.material.icons.filled.Sort
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.paging.LoadState
import androidx.paging.PagingData
import androidx.paging.cachedIn
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import coil.compose.AsyncImage
import com.nowen.video.v2.core.data.CatalogRepository
import com.nowen.video.v2.core.data.ServerSessionStore
import com.nowen.video.v2.core.designsystem.HillsChoiceRail
import com.nowen.video.v2.core.designsystem.HillsPrimaryAction
import com.nowen.video.v2.core.designsystem.HillsSecondaryAction
import com.nowen.video.v2.core.designsystem.HillsState
import com.nowen.video.v2.core.designsystem.HillsTextField
import com.nowen.video.v2.core.model.LibraryContentType
import com.nowen.video.v2.core.model.LibraryFilter
import com.nowen.video.v2.core.model.LibraryOrder
import com.nowen.video.v2.core.model.LibrarySort
import com.nowen.video.v2.core.model.LibrarySummary
import com.nowen.video.v2.core.model.MediaCard
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class LibraryUiState(
    val libraries: List<LibrarySummary> = emptyList(),
    val librariesLoading: Boolean = true,
    val librariesError: String? = null,
    val filter: LibraryFilter = LibraryFilter(),
)

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class LibraryViewModel @Inject constructor(
    private val repository: CatalogRepository,
    val sessionStore: ServerSessionStore,
) : ViewModel() {
    private val filterFlow = MutableStateFlow(LibraryFilter())
    private val _state = MutableStateFlow(LibraryUiState())
    val state: StateFlow<LibraryUiState> = _state
    val media: Flow<PagingData<MediaCard>> = filterFlow
        .flatMapLatest { repository.pagedMedia(it) }
        .cachedIn(viewModelScope)

    init {
        refreshLibraries()
    }

    fun refreshLibraries() {
        viewModelScope.launch {
            _state.update { it.copy(librariesLoading = true, librariesError = null) }
            repository.libraries()
                .onSuccess { libraries ->
                    _state.update {
                        it.copy(
                            libraries = libraries,
                            librariesLoading = false,
                            librariesError = null,
                        )
                    }
                }
                .onFailure { error ->
                    _state.update {
                        it.copy(
                            librariesLoading = false,
                            librariesError = error.message ?: "媒体库列表加载失败",
                        )
                    }
                }
        }
    }

    fun applyFilter(filter: LibraryFilter) {
        val normalized = filter.normalized()
        if (normalized == filterFlow.value) return
        filterFlow.value = normalized
        _state.update { it.copy(filter = normalized) }
    }

}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LibraryBrowseScreen(
    libraryId: String,
    libraryName: String,
    onBack: (() -> Unit)?,
    onMediaClick: (MediaCard) -> Unit,
    onOpenCollections: (() -> Unit)? = null,
    viewModel: LibraryViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsState()
    val session by viewModel.sessionStore.snapshot.collectAsState()
    val media = viewModel.media.collectAsLazyPagingItems()
    var showFilters by rememberSaveable(libraryId) { mutableStateOf(false) }

    LaunchedEffect(libraryId) {
        viewModel.applyFilter(
            LibraryFilter(
                libraryId = libraryId,
                sort = state.filter.sort,
                order = state.filter.order,
            ),
        )
    }

    LibraryCatalogPane(
        media = media,
        state = state,
        baseUrl = session.activeServer?.baseUrl,
        title = libraryName,
        onBack = onBack,
        onOpenCollections = onOpenCollections,
        onFilterClick = { showFilters = true },
        onFilterChange = viewModel::applyFilter,
        onMediaClick = onMediaClick,
        modifier = Modifier.fillMaxSize(),
    )

    if (showFilters) {
        LibraryFilterSheet(
            current = state.filter,
            libraries = state.libraries,
            librariesLoading = state.librariesLoading,
            librariesError = state.librariesError,
            lockedLibraryId = libraryId.takeIf { it.isNotBlank() },
            onRetryLibraries = viewModel::refreshLibraries,
            onApply = {
                viewModel.applyFilter(if (libraryId.isBlank()) it else it.copy(libraryId = libraryId))
                showFilters = false
            },
            onReset = {
                viewModel.applyFilter(LibraryFilter(libraryId = libraryId))
                showFilters = false
            },
            onDismiss = { showFilters = false },
        )
    }
}

@Composable
private fun LibraryCatalogPane(
    media: LazyPagingItems<MediaCard>,
    state: LibraryUiState,
    baseUrl: String?,
    title: String = "媒体库",
    onBack: (() -> Unit)? = null,
    onOpenCollections: (() -> Unit)? = null,
    onFilterClick: () -> Unit,
    onFilterChange: (LibraryFilter) -> Unit,
    onMediaClick: (MediaCard) -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .background(MaterialTheme.colorScheme.background)
            .windowInsetsPadding(WindowInsets.statusBars),
    ) {
        LibraryHeader(
            title = title,
            onBack = onBack,
        )
        LibraryQuickFilters(
            filter = state.filter,
            loadedCount = media.itemCount,
            onFilterClick = onFilterClick,
            onChange = onFilterChange,
            onOpenCollections = onOpenCollections,
        )

        Box(Modifier.weight(1f)) {
            when {
                media.loadState.refresh is LoadState.Loading && media.itemCount == 0 -> {
                    CircularProgressIndicator(Modifier.align(Alignment.Center))
                }

                media.loadState.refresh is LoadState.Error && media.itemCount == 0 -> {
                    val error = (media.loadState.refresh as LoadState.Error).error
                    HillsState(
                        title = "媒体库加载失败",
                        message = error.message ?: "无法连接服务器",
                        actionLabel = "重试",
                        onAction = media::retry,
                        modifier = Modifier.align(Alignment.Center),
                    )
                }

                media.itemCount == 0 -> {
                    HillsState(
                        title = if (state.filter.activeFilterCount > 0) "没有符合条件的内容" else "媒体库还是空的",
                        message = if (state.filter.activeFilterCount > 0) "尝试清除部分筛选条件或切换媒体库。" else "请先在服务器端添加媒体库并完成扫描。",
                        modifier = Modifier.align(Alignment.Center),
                    )
                }

                else -> LibraryGrid(
                    media = media,
                    baseUrl = baseUrl,
                    onMediaClick = onMediaClick,
                )
            }
        }
    }
}

@Composable
private fun LibraryGrid(
    media: LazyPagingItems<MediaCard>,
    baseUrl: String?,
    onMediaClick: (MediaCard) -> Unit,
) {
    LazyVerticalGrid(
        columns = GridCells.Fixed(3),
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 16.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalArrangement = Arrangement.spacedBy(22.dp),
    ) {
        items(count = media.itemCount) { index ->
            val item = media[index]
            if (item == null) {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .aspectRatio(2f / 3f)
                        .clip(MaterialTheme.shapes.large)
                        .background(MaterialTheme.colorScheme.surfaceVariant),
                )
            } else {
                LibraryGridPoster(
                    media = item,
                    imageUrl = resolveImage(baseUrl, item.resolvedPoster),
                    onClick = { onMediaClick(item) },
                )
            }
        }

        when (val append = media.loadState.append) {
            is LoadState.Loading -> item(span = { GridItemSpan(maxLineSpan) }) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(24.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator()
                }
            }

            is LoadState.Error -> item(span = { GridItemSpan(maxLineSpan) }) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(20.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text(
                        append.error.message ?: "下一页加载失败",
                        color = MaterialTheme.colorScheme.error,
                    )
                    HillsSecondaryAction(
                        label = "重试",
                        onClick = media::retry,
                        modifier = Modifier.width(96.dp),
                    )
                }
            }

            else -> Unit
        }
    }
}

@Composable
private fun LibraryGridPoster(
    media: MediaCard,
    imageUrl: String?,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .aspectRatio(2f / 3f)
                .clip(RoundedCornerShape(10.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant)
                .border(
                    1.dp,
                    MaterialTheme.colorScheme.outlineVariant,
                    RoundedCornerShape(10.dp),
                ),
        ) {
            AsyncImage(
                model = imageUrl,
                contentDescription = media.displayTitle,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
            if (media.isSeries && media.episodeCount > 0) {
                Text(
                    media.episodeCount.toString(),
                    color = Color.White,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .padding(6.dp)
                        .clip(androidx.compose.foundation.shape.CircleShape)
                        .background(Color(0xCC5D6F9A))
                        .padding(horizontal = 7.dp, vertical = 5.dp),
                )
            }
            media.rating.takeIf { it > 0 }?.let { rating ->
                Text(
                    "%.1f".format(rating),
                    color = Color.White,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .padding(5.dp)
                        .clip(RoundedCornerShape(7.dp))
                        .background(Color.Black.copy(alpha = 0.62f))
                        .border(1.dp, Color.White.copy(alpha = 0.10f), RoundedCornerShape(7.dp))
                        .padding(horizontal = 5.dp, vertical = 2.dp),
                )
            }
            if (media.normalizedProgress > 0f) {
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .fillMaxWidth(media.normalizedProgress)
                        .height(3.dp)
                        .background(MaterialTheme.colorScheme.primary),
                )
            }
        }
        Text(
            media.displayTitle,
            color = MaterialTheme.colorScheme.onSurface,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.SemiBold,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            textAlign = androidx.compose.ui.text.style.TextAlign.Center,
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 7.dp),
        )
        media.year?.let { year ->
            Text(
                year.toString(),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                style = MaterialTheme.typography.bodySmall,
                textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(top = 1.dp),
            )
        }
    }
}

@Composable
private fun LibraryHeader(
    title: String,
    onBack: (() -> Unit)?,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = 20.dp, end = 10.dp, top = 12.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回媒体库首页")
            }
            Spacer(Modifier.width(4.dp))
        }
        Text(
            title,
            style = MaterialTheme.typography.headlineMedium,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun LibraryQuickFilters(
    filter: LibraryFilter,
    loadedCount: Int,
    onFilterClick: () -> Unit,
    onChange: (LibraryFilter) -> Unit,
    onOpenCollections: (() -> Unit)? = null,
) {
    var query by rememberSaveable { mutableStateOf(filter.query) }
    var showSort by rememberSaveable { mutableStateOf(false) }
    val latestFilter by rememberUpdatedState(filter)
    LaunchedEffect(filter.query) { if (query != filter.query) query = filter.query }
    LaunchedEffect(query) {
        delay(300)
        if (query.trim() != latestFilter.query) onChange(latestFilter.copy(query = query))
    }
    Column {
        val types = listOf(
            LibraryContentType.All to "全部内容",
            LibraryContentType.Movies to "电影",
            LibraryContentType.Series to "剧集",
        )
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            HillsChoiceRail(
                options = types.map { it.first.name to it.second },
                selected = filter.contentType.name,
                onSelect = { key -> onChange(filter.copy(contentType = LibraryContentType.valueOf(key))) },
                modifier = Modifier.weight(1f),
            )
            if (onOpenCollections != null) TextButton(onClick = onOpenCollections) { Text("合集", maxLines = 1) }
        }
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(3.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            HillsTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = "搜索当前内容",
                leadingIcon = Icons.Default.Search,
                modifier = Modifier.weight(1f),
            )
            Box {
                IconButton(onClick = { showSort = true }) {
                    Icon(Icons.Default.Sort, contentDescription = "排序", tint = MaterialTheme.colorScheme.primary)
                }
                DropdownMenu(expanded = showSort, onDismissRequest = { showSort = false }) {
                    LibrarySort.entries.forEach { sort ->
                        LibraryOrder.entries.forEach { direction ->
                            val label = sortLabel(sort) + if (direction == LibraryOrder.Ascending) "升序" else "降序"
                            val active = sort == filter.sort && direction == filter.order
                            DropdownMenuItem(
                                text = { Text(label, color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface) },
                                onClick = { showSort = false; onChange(filter.copy(query = query, sort = sort, order = direction)) },
                            )
                        }
                    }
                }
            }
            IconButton(onClick = onFilterClick) {
                Icon(Icons.Default.FilterList, contentDescription = "筛选", tint = MaterialTheme.colorScheme.onSurface)
            }
        }
        if (loadedCount > 0) Text(
            "已加载 $loadedCount 项",
            Modifier.padding(start = 15.dp, bottom = 7.dp),
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        HorizontalDivider()
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LibraryFilterSheet(
    current: LibraryFilter,
    libraries: List<LibrarySummary>,
    librariesLoading: Boolean,
    librariesError: String?,
    lockedLibraryId: String? = null,
    onRetryLibraries: () -> Unit,
    onApply: (LibraryFilter) -> Unit,
    onReset: () -> Unit,
    onDismiss: () -> Unit,
) {
    var draft by remember(current) { mutableStateOf(current) }
    var yearFromText by remember(current) { mutableStateOf(current.yearFrom?.toString().orEmpty()) }
    var yearToText by remember(current) { mutableStateOf(current.yearTo?.toString().orEmpty()) }

    androidx.compose.ui.window.Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(20.dp),
            shape = RoundedCornerShape(24.dp),
            color = MaterialTheme.colorScheme.surface,
            border = androidx.compose.foundation.BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.86f)),
            shadowElevation = 3.dp,
        ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 20.dp),
        ) {
            Text("筛选媒体库", style = MaterialTheme.typography.headlineSmall)
            Spacer(Modifier.height(18.dp))
            HillsTextField(
                value = draft.query,
                onValueChange = { draft = draft.copy(query = it) },
                placeholder = "标题关键字",
            )
            Spacer(Modifier.height(12.dp))
            HillsTextField(
                value = draft.genre,
                onValueChange = { draft = draft.copy(genre = it) },
                placeholder = "类型标签，例如：科幻、喜剧",
            )

            if (lockedLibraryId == null) {
                FilterSectionTitle("媒体库")
                when {
                    librariesLoading -> CircularProgressIndicator(Modifier.padding(8.dp))
                    librariesError != null -> Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            librariesError,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.weight(1f),
                        )
                        TextButton(onClick = onRetryLibraries) { Text("重试") }
                    }

                    else -> HillsChoiceRail(
                        options = listOf("" to "全部") + libraries.map { it.id to it.name },
                        selected = draft.libraryId.orEmpty(),
                        onSelect = { selected -> draft = draft.copy(libraryId = selected.ifBlank { null }) },
                    )
                }
            }

            FilterSectionTitle("内容类型")
            HillsChoiceRail(
                options = LibraryContentType.entries.map { it.name to contentTypeLabel(it) },
                selected = draft.contentType.name,
                onSelect = { key -> draft = draft.copy(contentType = LibraryContentType.valueOf(key)) },
            )

            FilterSectionTitle("年份范围")
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                HillsTextField(
                    value = yearFromText,
                    onValueChange = { yearFromText = it.filter(Char::isDigit).take(4) },
                    placeholder = "起始年份",
                    modifier = Modifier.weight(1f),
                )
                HillsTextField(
                    value = yearToText,
                    onValueChange = { yearToText = it.filter(Char::isDigit).take(4) },
                    placeholder = "结束年份",
                    modifier = Modifier.weight(1f),
                )
            }

            FilterSectionTitle("排序")
            HillsChoiceRail(
                options = LibrarySort.entries.map { it.name to sortLabel(it) },
                selected = draft.sort.name,
                onSelect = { key -> draft = draft.copy(sort = LibrarySort.valueOf(key)) },
            )
            HillsChoiceRail(
                options = LibraryOrder.entries.map { it.name to if (it == LibraryOrder.Ascending) "升序" else "降序" },
                selected = draft.order.name,
                onSelect = { key -> draft = draft.copy(order = LibraryOrder.valueOf(key)) },
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 28.dp, bottom = 24.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                HillsPrimaryAction(label = "重置", onClick = onReset, modifier = Modifier.weight(1f))
                HillsPrimaryAction(
                    label = "应用",
                    onClick = {
                        onApply(
                            draft.copy(
                                yearFrom = yearFromText.toIntOrNull(),
                                yearTo = yearToText.toIntOrNull(),
                            ).normalized(),
                        )
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
        }
    }
}

@Composable
private fun FilterSectionTitle(title: String) {
    Text(
        title,
        style = MaterialTheme.typography.titleMedium,
        modifier = Modifier.padding(top = 20.dp, bottom = 8.dp),
    )
}

@Composable
private fun ChoiceRow(content: @Composable RowScope.() -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        content = content,
    )
}

internal fun libraryFilterSummary(filter: LibraryFilter): String = buildList {
    add(contentTypeLabel(filter.contentType))
    add(sortLabel(filter.sort) + if (filter.order == LibraryOrder.Ascending) "升序" else "降序")
    filter.yearFrom?.let { start ->
        add(if (filter.yearTo != null) "$start–${filter.yearTo}" else "$start 年后")
    } ?: filter.yearTo?.let { add("${it} 年前") }
    filter.genre.takeIf(String::isNotBlank)?.let(::add)
}.joinToString(" · ")

internal fun contentTypeLabel(type: LibraryContentType): String = when (type) {
    LibraryContentType.All -> "全部"
    LibraryContentType.Movies -> "电影"
    LibraryContentType.Series -> "剧集"
}

internal fun sortLabel(sort: LibrarySort): String = when (sort) {
    LibrarySort.Added -> "最近添加"
    LibrarySort.Title -> "标题"
    LibrarySort.Year -> "年份"
    LibrarySort.Rating -> "评分"
}

internal fun resolveImage(baseUrl: String?, path: String?): String? {
    if (path.isNullOrBlank()) return null
    if (path.startsWith("http://") || path.startsWith("https://")) return path
    val server = baseUrl?.trimEnd('/') ?: return null
    return "$server/${path.trimStart('/')}"
}
