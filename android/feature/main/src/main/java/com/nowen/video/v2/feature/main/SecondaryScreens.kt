package com.nowen.video.v2.feature.main

import androidx.compose.material.icons.filled.Close
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import coil.compose.AsyncImage
import com.nowen.video.v2.core.data.NowenRepository
import com.nowen.video.v2.core.data.ServerSessionStore
import com.nowen.video.v2.core.data.SocialCatalogRepository
import com.nowen.video.v2.core.designsystem.HillsScreen
import com.nowen.video.v2.core.designsystem.HillsState
import com.nowen.video.v2.core.designsystem.HillsTextField
import com.nowen.video.v2.core.designsystem.NowenMobileMetrics
import com.nowen.video.v2.core.designsystem.NowenMotion
import com.nowen.video.v2.core.model.MediaCard
import com.nowen.video.v2.core.model.MovieCollection
import com.nowen.video.v2.core.model.Person
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

private enum class SearchMediaKind(val label: String) {
    Movie("电影"),
    Series("剧集"),
    Episode("单集"),
}

data class SearchUiState(
    val query: String = "",
    val loading: Boolean = false,
    val mediaResults: List<MediaCard> = emptyList(),
    val peopleResults: List<Person> = emptyList(),
    val collectionResults: List<MovieCollection> = emptyList(),
    val unavailableSections: List<String> = emptyList(),
    val error: String? = null,
) {
    val hasResults: Boolean
        get() = mediaResults.isNotEmpty() || peopleResults.isNotEmpty() || collectionResults.isNotEmpty()

    val unavailableMessage: String?
        get() = unavailableSections.takeIf { it.isNotEmpty() }
            ?.joinToString(prefix = "部分结果暂不可用：", separator = "、")
}

@HiltViewModel
class SearchViewModel @Inject constructor(
    private val repository: NowenRepository,
    private val socialRepository: SocialCatalogRepository,
    val store: ServerSessionStore,
) : ViewModel() {
    private val _state = MutableStateFlow(SearchUiState())
    val state: StateFlow<SearchUiState> = _state
    private var searchJob: Job? = null

    fun query(value: String) {
        _state.update { it.copy(query = value, error = null) }
        searchJob?.cancel()
        if (value.isBlank()) {
            _state.value = SearchUiState(query = value)
            return
        }
        searchJob = viewModelScope.launch {
            delay(280)
            val keyword = value.trim()
            _state.update { it.copy(loading = true, error = null, unavailableSections = emptyList()) }

            val mediaDeferred = async { repository.search(keyword) }
            val peopleDeferred = async { socialRepository.searchPeople(keyword) }
            val collectionsDeferred = async { socialRepository.searchCollections(keyword) }

            val media = mediaDeferred.await()
            val people = peopleDeferred.await()
            val collections = collectionsDeferred.await()
            val unavailable = buildList {
                if (media.isFailure) add("影视")
                if (people.isFailure) add("人物")
                if (collections.isFailure) add("合集")
            }

            if (unavailable.size == 3) {
                val error = media.exceptionOrNull()
                    ?: people.exceptionOrNull()
                    ?: collections.exceptionOrNull()
                _state.update {
                    it.copy(
                        loading = false,
                        mediaResults = emptyList(),
                        peopleResults = emptyList(),
                        collectionResults = emptyList(),
                        unavailableSections = emptyList(),
                        error = error?.message ?: "搜索失败",
                    )
                }
            } else {
                _state.update {
                    it.copy(
                        loading = false,
                        mediaResults = media.getOrDefault(emptyList()),
                        peopleResults = people.getOrDefault(emptyList()),
                        collectionResults = collections.getOrDefault(emptyList()),
                        unavailableSections = unavailable,
                        error = null,
                    )
                }
            }
        }
    }
}

@Composable
fun SearchScreen(
    modifier: Modifier = Modifier,
    initialQuery: String = "",
    focusRequested: Boolean = false,
    onFocusHandled: () -> Unit = {},
    onMediaClick: (MediaCard) -> Unit,
    onPersonClick: (String) -> Unit,
    onCollectionClick: (String) -> Unit,
    viewModel: SearchViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsState()
    val session by viewModel.store.snapshot.collectAsState()
    var selectedKinds by rememberSaveable { mutableStateOf(SearchMediaKind.entries.toSet()) }

    val searchFocus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(focusRequested) {
        if (focusRequested) {
            searchFocus.requestFocus()
            keyboard?.show()
            onFocusHandled()
        }
    }

    LaunchedEffect(initialQuery) {
        if (initialQuery.isNotBlank() && state.query != initialQuery) {
            viewModel.query(initialQuery)
        }
    }
    LaunchedEffect(state.query) {
        selectedKinds = SearchMediaKind.entries.toSet()
    }

    HillsScreen(modifier) { topPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(topPadding)
                .statusBarsPadding()
                .imePadding()
                .padding(horizontal = 20.dp, vertical = 12.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                HillsTextField(
                    value = state.query,
                    onValueChange = viewModel::query,
                    placeholder = "输入搜索内容",
                    leadingIcon = Icons.Default.Search,
                    modifier = Modifier.weight(1f).focusRequester(searchFocus),
                )
                if (state.query.isNotBlank()) IconButton(onClick = { viewModel.query("") }) {
                    Icon(Icons.Default.Close, contentDescription = "清空搜索")
                }
            }
            if (state.query.isBlank()) {
                Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                    HillsState("搜索影视", "输入片名、演员或剧集名称。")
                }
            }
            if (state.query.isNotBlank()) {
                val availableKinds = state.mediaResults.mapNotNull { media ->
                    when (media.type.lowercase()) {
                        "movie" -> SearchMediaKind.Movie
                        "series" -> SearchMediaKind.Series
                        "episode" -> SearchMediaKind.Episode
                        else -> null
                    }
                }.toSet()
                if (!state.loading && availableKinds.isNotEmpty()) {
                    Spacer(Modifier.height(12.dp))
                    SearchMediaKindRail(
                        availableKinds = availableKinds,
                        selectedKinds = selectedKinds,
                        onToggle = { kind ->
                            selectedKinds = selectedKinds.toMutableSet().apply {
                                if (!add(kind)) remove(kind)
                            }
                        },
                    )
                    Spacer(Modifier.height(16.dp))
                } else {
                    Spacer(Modifier.height(16.dp))
                }
                val effectiveKinds = selectedKinds.intersect(availableKinds)
                val filteredMedia = state.mediaResults.filter { media ->
                    when (media.type.lowercase()) {
                        "movie" -> SearchMediaKind.Movie in effectiveKinds
                        "series" -> SearchMediaKind.Series in effectiveKinds
                        "episode" -> SearchMediaKind.Episode in effectiveKinds
                        else -> false
                    }
                }
                when {
                    state.loading -> Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics { liveRegion = LiveRegionMode.Polite },
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                        Text("正在搜索", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    state.error != null -> HillsState("搜索失败", state.error!!)
                    filteredMedia.isEmpty() && state.peopleResults.isEmpty() && state.collectionResults.isEmpty() ->
                        HillsState("没有找到结果", "换一个关键词试试。")
                    else -> {
                        LazyColumn(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                            contentPadding = PaddingValues(bottom = 24.dp),
                        ) {
                            state.unavailableMessage?.let { warning ->
                                item { Text(warning, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                            }
                            if (filteredMedia.isNotEmpty()) {
                                item { SearchSectionHeader("影视", filteredMedia.size) }
                                items(filteredMedia, key = { "media-${it.resolvedId}" }) { media ->
                                    SearchMediaRow(
                                        media = media,
                                        imageUrl = resolveImage(session.activeServer?.baseUrl, media.resolvedPoster),
                                        onClick = { onMediaClick(media) },
                                    )
                                }
                            }
                            if (state.peopleResults.isNotEmpty()) {
                                item { SearchSectionHeader("人物", state.peopleResults.size) }
                                item {
                                    LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                        items(state.peopleResults, key = { it.id }) { person ->
                                            SearchPersonCard(
                                                person = person,
                                                imageUrl = personProfileUrl(session.activeServer?.baseUrl, person.id),
                                                onClick = { onPersonClick(person.id) },
                                            )
                                        }
                                    }
                                }
                            }
                            if (state.collectionResults.isNotEmpty()) {
                                item { SearchSectionHeader("电影合集", state.collectionResults.size) }
                                items(state.collectionResults, key = { "collection-${it.id}" }) { collection ->
                                    SearchCollectionRow(
                                        collection = collection,
                                        imageUrl = collectionPosterUrl(session.activeServer?.baseUrl, collection.id),
                                        onClick = { onCollectionClick(collection.id) },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SearchMediaKindRail(
    availableKinds: Set<SearchMediaKind>,
    selectedKinds: Set<SearchMediaKind>,
    onToggle: (SearchMediaKind) -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(androidx.compose.foundation.rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(22.dp),
    ) {
        SearchMediaKind.entries.filter { it in availableKinds }.forEach { kind ->
            val selected = kind in selectedKinds
            val color by animateColorAsState(
                targetValue = if (selected) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                animationSpec = tween(NowenMotion.ContentEnterMs),
                label = "search_filter",
            )
            Box(
                modifier = Modifier
                    .defaultMinSize(
                        minWidth = NowenMobileMetrics.TouchTarget,
                        minHeight = NowenMobileMetrics.TouchTarget,
                    )
                    .clip(RoundedCornerShape(8.dp))
                    .toggleable(value = selected, role = Role.Checkbox, onValueChange = { onToggle(kind) })
                    .padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(kind.label, color = color, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            }
        }
    }
}

@Composable
private fun SearchSectionHeader(title: String, count: Int) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(title, style = MaterialTheme.typography.titleLarge)
        Text("$count 项", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun SearchMediaRow(
    media: MediaCard,
    imageUrl: String?,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        AsyncImage(
            model = imageUrl,
            contentDescription = media.displayTitle,
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .width(118.dp)
                .aspectRatio(16f / 9f)
                .clip(RoundedCornerShape(10.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant),
        )
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(media.displayTitle, style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            val subtitle = listOfNotNull(
                media.year?.toString(),
                media.episodeTitle.takeIf { it.isNotBlank() },
                media.type.takeIf { it.isNotBlank() }?.let { if (it.equals("series", true)) "剧集" else null },
            ).joinToString(" · ")
            if (subtitle.isNotBlank()) {
                Spacer(Modifier.height(4.dp))
                Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Icon(Icons.Default.ChevronRight, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun SearchCollectionRow(
    collection: MovieCollection,
    imageUrl: String?,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        AsyncImage(
            model = imageUrl,
            contentDescription = collection.displayName(!LocalIsEnglish.current),
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .width(72.dp)
                .aspectRatio(2f / 3f)
                .clip(RoundedCornerShape(10.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant),
        )
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(collection.displayName(!LocalIsEnglish.current), style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            val subtitle = listOfNotNull(
                collection.yearRange.takeIf { it.isNotBlank() },
                collection.mediaCount.takeIf { it > 0 }?.let { "$it 部" },
            ).joinToString(" · ")
            if (subtitle.isNotBlank()) {
                Spacer(Modifier.height(4.dp))
                Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        Icon(Icons.Default.ChevronRight, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun SearchPersonCard(
    person: Person,
    imageUrl: String?,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .width(92.dp)
            .clickable(onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        AsyncImage(
            model = imageUrl,
            contentDescription = person.name,
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .size(76.dp)
                .clip(RoundedCornerShape(38.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant),
        )
        Spacer(Modifier.height(8.dp))
        Text(person.name, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(person.originalName.ifBlank { "演职人员" }, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
