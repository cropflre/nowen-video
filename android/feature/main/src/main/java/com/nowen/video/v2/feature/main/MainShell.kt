package com.nowen.video.v2.feature.main

import android.Manifest
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CloudDownload
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Collections
import androidx.compose.material.icons.filled.Movie
import androidx.compose.material.icons.filled.VideoLibrary
import androidx.compose.material.icons.filled.Favorite
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.VideoLibrary
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.FavoriteBorder
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import com.nowen.video.v2.core.data.NowenRepository
import com.nowen.video.v2.core.data.PlayerPreferences
import com.nowen.video.v2.core.data.PlayerPreferencesStore
import com.nowen.video.v2.core.data.ProgressRepository
import com.nowen.video.v2.core.data.ServerSessionStore
import com.nowen.video.v2.core.model.LibrarySummary
import com.nowen.video.v2.core.model.MediaCard
import com.nowen.video.v2.core.designsystem.HillsBottomDock
import com.nowen.video.v2.core.designsystem.HillsMetrics
import com.nowen.video.v2.core.designsystem.HillsPressable
import com.nowen.video.v2.core.designsystem.NowenTheme
import com.nowen.video.v2.core.designsystem.nowenAtmosphere
import com.nowen.video.v2.core.designsystem.NowenMotion
import com.nowen.video.v2.core.designsystem.NowenMobileMetrics
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

enum class MainTab(
    val route: String,
    val label: String,
    val icon: ImageVector,
    val selectedIcon: ImageVector,
) {
    Home("home", "首页", Icons.Outlined.Home, Icons.Filled.Home),
    Browse("browse", "找片", Icons.Outlined.Movie, Icons.Filled.Movie),
    Libraries("libraries", "片库", Icons.Outlined.VideoLibrary, Icons.Filled.VideoLibrary),
    Search("search", "搜索", Icons.Outlined.Search, Icons.Filled.Search),
    Favorites("favorites", "想看", Icons.Outlined.FavoriteBorder, Icons.Filled.Favorite),
    Profile("profile", "我的", Icons.Outlined.Person, Icons.Filled.Person),
}

private const val LIBRARY_BROWSE_ROUTE = "library/{libraryId}/{libraryName}"
private const val DETAIL_ROUTE = "detail/{mediaId}"
private const val SERIES_DETAIL_ROUTE = "series/{seriesId}"
private const val SEASON_EPISODES_ROUTE = "series/{seriesId}/season/{seasonNumber}"
private const val PLAYER_ROUTE = "player/{mediaId}"
private const val OFFLINE_PLAYER_ROUTE = "offline/{mediaId}"
private const val DOWNLOADS_ROUTE = "downloads"
private const val FAVORITES_ROUTE = "favorites"
private const val HISTORY_ROUTE = "history"
private const val COLLECTIONS_ROUTE = "collections"
private const val COLLECTION_DETAIL_ROUTE = "collection/{collectionId}"
private const val PERSON_DETAIL_ROUTE = "person/{personId}"
private const val SETTINGS_ROUTE = "settings"

private val detailEnterTransition = fadeIn(tween(180)) + slideInHorizontally(tween(180)) { it / 12 }
private val detailExitTransition = fadeOut(tween(140)) + slideOutHorizontally(tween(140)) { -it / 20 }
private val detailPopEnterTransition = fadeIn(tween(160)) + slideInHorizontally(tween(160)) { -it / 20 }
private val detailPopExitTransition = fadeOut(tween(120)) + slideOutHorizontally(tween(120)) { it / 12 }

@HiltViewModel
class MainShellViewModel @Inject constructor(
    private val repository: NowenRepository,
    private val progressRepository: ProgressRepository,
    playerPreferencesStore: PlayerPreferencesStore,
    val store: ServerSessionStore,
) : ViewModel() {
    val playerPreferences: StateFlow<PlayerPreferences> = playerPreferencesStore.preferences.stateIn(
        viewModelScope,
        SharingStarted.Eagerly,
        PlayerPreferences(),
    )

    fun preparePlaybackStart(mediaId: String, positionSeconds: Double) {
        progressRepository.prepareNextPlaybackStart(mediaId, positionSeconds)
    }

    fun logout() {
        viewModelScope.launch { repository.logout() }
    }
}

@Composable
fun MainShell(dark: Boolean, onToggleTheme: () -> Unit, viewModel: MainShellViewModel = hiltViewModel()) {
    val navController = rememberNavController()
    val backStackEntry by navController.currentBackStackEntryAsState()
    val currentRoute = backStackEntry?.destination?.route
    val session by viewModel.store.snapshot.collectAsState()
    val child = session.user?.childMode == true
    val selectedTab = when (currentRoute) {
        MainTab.Home.route -> MainTab.Home
        MainTab.Browse.route, COLLECTIONS_ROUTE, COLLECTION_DETAIL_ROUTE -> MainTab.Browse
        MainTab.Libraries.route, LIBRARY_BROWSE_ROUTE -> MainTab.Libraries
        MainTab.Profile.route, HISTORY_ROUTE, DOWNLOADS_ROUTE, SETTINGS_ROUTE -> MainTab.Profile
        MainTab.Favorites.route -> MainTab.Favorites
        MainTab.Search.route, PERSON_DETAIL_ROUTE -> MainTab.Search
        else -> null
    }
    val searchKeyboardVisible = currentRoute == MainTab.Search.route &&
        WindowInsets.ime.getBottom(LocalDensity.current) > 0
    val showBottomBar = !searchKeyboardVisible &&
        currentRoute != PLAYER_ROUTE &&
        currentRoute != OFFLINE_PLAYER_ROUTE &&
        currentRoute != LIBRARY_BROWSE_ROUTE &&
        currentRoute != DETAIL_ROUTE &&
        currentRoute != SERIES_DETAIL_ROUTE &&
        currentRoute != SEASON_EPISODES_ROUTE
    val playerPreferences by viewModel.playerPreferences.collectAsState()
    val context = LocalContext.current
    var askedDownloadNotificationPermission by rememberSaveable { mutableStateOf(false) }
    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { }

    LaunchedEffect(currentRoute) {
        if (
            currentRoute == DOWNLOADS_ROUTE &&
            !askedDownloadNotificationPermission &&
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            askedDownloadNotificationPermission = true
            notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    var recentLibraryId by rememberSaveable(session.activeServerId, session.user?.id) { mutableStateOf("") }
    var recentLibraryName by rememberSaveable(session.activeServerId, session.user?.id) { mutableStateOf("") }
    fun openLibraryBrowse(library: LibrarySummary) {
        if (library.id.isBlank()) return
        recentLibraryId = library.id
        recentLibraryName = library.name
        navController.navigate("library/${Uri.encode(library.id)}/${Uri.encode(library.name)}")
    }

    fun openDetail(mediaId: String) {
        if (mediaId.isNotBlank()) navController.navigate("detail/${Uri.encode(mediaId)}")
    }

    fun openSeries(seriesId: String) {
        if (seriesId.isNotBlank()) navController.navigate("series/${Uri.encode(seriesId)}")
    }

    fun openSeason(seriesId: String, seasonNumber: Int) {
        if (seriesId.isNotBlank()) {
            navController.navigate("series/${Uri.encode(seriesId)}/season/$seasonNumber")
        }
    }

    fun openCatalogDetail(card: MediaCard) {
        val id = card.resolvedId
        if (id.isBlank()) return
        if (card.isSeries) openSeries(id) else openDetail(id)
    }

    fun openPlayer(mediaId: String) {
        if (mediaId.isNotBlank()) navController.navigate("player/${Uri.encode(mediaId)}")
    }

    fun openPlayerAt(mediaId: String, positionSeconds: Double) {
        if (mediaId.isBlank()) return
        viewModel.preparePlaybackStart(mediaId, positionSeconds)
        openPlayer(mediaId)
    }

    fun openOfflinePlayer(mediaId: String) {
        if (mediaId.isNotBlank()) navController.navigate("offline/${Uri.encode(mediaId)}")
    }

    fun openCollection(collectionId: String) {
        if (collectionId.isNotBlank()) navController.navigate("collection/${Uri.encode(collectionId)}")
    }

    fun openPerson(personId: String) {
        if (personId.isNotBlank()) navController.navigate("person/${Uri.encode(personId)}")
    }

    fun openSearch(query: String) {
        val normalized = query.trim()
        if (normalized.isBlank()) return
        val searchEntry = runCatching {
            navController.getBackStackEntry(MainTab.Search.route)
        }.getOrNull()
        searchEntry?.savedStateHandle?.set("search_query", normalized)
        navController.navigate(MainTab.Search.route) {
            launchSingleTop = true
        }
        navController.currentBackStackEntry?.savedStateHandle?.set("search_query", normalized)
    }

    fun selectTab(item: MainTab) {
        navController.navigate(item.route) {
            popUpTo(MainTab.Home.route) { saveState = true }
            launchSingleTop = true
            restoreState = true
        }
    }
    var showWorkspace by rememberSaveable { mutableStateOf(false) }
    val homeScroll = rememberLazyListState()
    val scrollScope = rememberCoroutineScope()
    LaunchedEffect(currentRoute) { showWorkspace = false }
    BackHandler(enabled = showWorkspace) { showWorkspace = false }
    val showToolbar = currentRoute == MainTab.Home.route ||
        currentRoute == MainTab.Profile.route || currentRoute == MainTab.Libraries.route
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    // Match the floating dock's real geometry, including gesture/3-button navigation.
    val navigationBottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val dockContentInset = HillsMetrics.dockHeight + HillsMetrics.dockBottomGap * 2 + navigationBottomInset

    Box(Modifier.fillMaxSize().nowenAtmosphere()) {
        NavHost(
            navController = navController,
            startDestination = MainTab.Home.route,
            modifier = Modifier.fillMaxSize().padding(
                top = if (showToolbar) 58.dp + topInset else 0.dp,
                bottom = if (showBottomBar) dockContentInset else 0.dp,
            ),
            enterTransition = { fadeIn(tween(NowenMotion.ContentEnterMs)) },
            exitTransition = { fadeOut(tween(NowenMotion.ContentExitMs)) },
        ) {
            composable(MainTab.Home.route) {
                WebMobileHomeScreen(
                    listState = homeScroll,
                    onMediaClick = ::openCatalogDetail,
                    onPlay = ::openPlayer,
                    onLibraryClick = { selectTab(MainTab.Browse) },
                    onLibraryHub = { selectTab(MainTab.Libraries) },
                    onHistoryClick = { navController.navigate(HISTORY_ROUTE) },
                    recentLibraryId = recentLibraryId,
                    onRecentLibrary = { openLibraryBrowse(LibrarySummary(recentLibraryId, recentLibraryName)) },
                )
            }
            composable(MainTab.Browse.route) {
                LibraryBrowseScreen(
                    libraryId = "",
                    libraryName = "找片",
                    onBack = null,
                    onMediaClick = ::openCatalogDetail,
                    onOpenCollections = if (child) null else ({ navController.navigate(COLLECTIONS_ROUTE) }),
                )
            }
            composable(MainTab.Libraries.route) {
                MobileWebLibraryHub(onOpen = ::openLibraryBrowse, onBrowseAll = { selectTab(MainTab.Browse) })
            }
            composable(MainTab.Profile.route) {
                MobileWebProfile(
                    username = session.user?.let { it.nickname.ifBlank { it.username } }.orEmpty(),
                    onHistory = { navController.navigate(HISTORY_ROUTE) },
                    onDownloads = { navController.navigate(DOWNLOADS_ROUTE) },
                    onFavorites = { selectTab(MainTab.Favorites) },
                    onSettings = { navController.navigate(SETTINGS_ROUTE) },
                )
            }
            composable(
                route = LIBRARY_BROWSE_ROUTE,
                arguments = listOf(
                    navArgument("libraryId") { type = NavType.StringType },
                    navArgument("libraryName") { type = NavType.StringType },
                ),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                LibraryBrowseScreen(
                    libraryId = entry.arguments?.getString("libraryId").orEmpty(),
                    libraryName = entry.arguments?.getString("libraryName").orEmpty(),
                    onBack = { navController.popBackStack() },
                    onMediaClick = ::openCatalogDetail,
                )
            }
            composable(MainTab.Search.route) { entry ->
                val initialQuery by entry.savedStateHandle
                    .getStateFlow("search_query", "")
                    .collectAsState()
                val focusRequested by entry.savedStateHandle.getStateFlow("focus_search", false).collectAsState()
                SearchScreen(
                    initialQuery = initialQuery,
                    focusRequested = focusRequested,
                    onFocusHandled = { entry.savedStateHandle["focus_search"] = false },
                    onMediaClick = ::openCatalogDetail,
                    onPersonClick = ::openPerson,
                    onCollectionClick = ::openCollection,
                )
            }
            composable(DOWNLOADS_ROUTE) {
                DownloadsScreen(
                    onBack = { navController.popBackStack() },
                    onPlayOffline = ::openOfflinePlayer,
                )
            }
            composable(SETTINGS_ROUTE) {
                MobileSettingsScreen(onBack = { navController.popBackStack() })
            }
            composable(MainTab.Favorites.route) {
                PagedFavoritesScreen(
                    primaryDestination = true,
                    onMediaClick = ::openCatalogDetail,
                )
            }
            composable(HISTORY_ROUTE) {
                PagedHistoryScreen(
                    onBack = { navController.popBackStack() },
                    onMediaClick = ::openCatalogDetail,
                    onPlay = ::openPlayer,
                )
            }
            composable(COLLECTIONS_ROUTE) {
                CollectionsScreen(
                    onBack = { navController.popBackStack() },
                    onCollectionClick = ::openCollection,
                )
            }
            composable(
                route = COLLECTION_DETAIL_ROUTE,
                arguments = listOf(navArgument("collectionId") { type = NavType.StringType }),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                CollectionDetailScreen(
                    collectionId = entry.arguments?.getString("collectionId").orEmpty(),
                    onBack = { navController.popBackStack() },
                    onMediaClick = ::openDetail,
                )
            }
            composable(
                route = PERSON_DETAIL_ROUTE,
                arguments = listOf(navArgument("personId") { type = NavType.StringType }),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                PersonDetailScreen(
                    personId = entry.arguments?.getString("personId").orEmpty(),
                    onBack = { navController.popBackStack() },
                    onMediaClick = ::openDetail,
                    onSeriesClick = ::openSeries,
                )
            }
            composable(
                route = SERIES_DETAIL_ROUTE,
                arguments = listOf(navArgument("seriesId") { type = NavType.StringType }),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                NowenTheme(darkTheme = true, atmosphere = false) {
                    SeriesDetailScreen(
                        seriesId = entry.arguments?.getString("seriesId").orEmpty(),
                        onBack = { navController.popBackStack() },
                        onEpisodeClick = ::openDetail,
                        onPlayEpisode = ::openPlayer,
                        onGenreClick = ::openSearch,
                        onPersonClick = ::openPerson,
                        onSeasonClick = { season -> openSeason(entry.arguments?.getString("seriesId").orEmpty(), season) },
                    )
                }
            }
            composable(
                route = SEASON_EPISODES_ROUTE,
                arguments = listOf(
                    navArgument("seriesId") { type = NavType.StringType },
                    navArgument("seasonNumber") { type = NavType.IntType },
                ),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                SeasonEpisodesScreen(
                    seriesId = entry.arguments?.getString("seriesId").orEmpty(),
                    seasonNumber = entry.arguments?.getInt("seasonNumber") ?: 1,
                    onBack = { navController.popBackStack() },
                    onEpisodeClick = ::openDetail,
                    onPlayEpisode = ::openPlayer,
                )
            }
            composable(
                route = DETAIL_ROUTE,
                arguments = listOf(navArgument("mediaId") { type = NavType.StringType }),
                enterTransition = { detailEnterTransition },
                exitTransition = { detailExitTransition },
                popEnterTransition = { detailPopEnterTransition },
                popExitTransition = { detailPopExitTransition },
            ) { entry ->
                val mediaId = entry.arguments?.getString("mediaId").orEmpty()
                NowenTheme(darkTheme = true, atmosphere = false) {
                    MediaDetailScreen(
                        mediaId = mediaId,
                        onBack = { navController.popBackStack() },
                        onPlay = ::openPlayer,
                        onHighlightPlay = ::openPlayerAt,
                        onPersonClick = ::openPerson,
                        onCollectionClick = ::openCollection,
                        onMediaClick = ::openDetail,
                        onRecommendationClick = ::openCatalogDetail,
                        onSeriesClick = ::openSeries,
                    )
                }
            }
            composable(
                route = PLAYER_ROUTE,
                arguments = listOf(navArgument("mediaId") { type = NavType.StringType }),
            ) { entry ->
                val mediaId = entry.arguments?.getString("mediaId").orEmpty()
                PlaybackPictureInPictureBinding(enabled = playerPreferences.pictureInPictureEnabled) { _, pipAvailable ->
                    PlayerScreen(
                        mediaId = mediaId,
                        pictureInPictureAvailable = pipAvailable,
                        onBack = { navController.popBackStack() },
                        onPlayNext = { nextId ->
                            navController.navigate("player/${Uri.encode(nextId)}") {
                                popUpTo(entry.destination.id) { inclusive = true }
                                launchSingleTop = true
                            }
                        },
                    )
                }
            }
            composable(
                route = OFFLINE_PLAYER_ROUTE,
                arguments = listOf(navArgument("mediaId") { type = NavType.StringType }),
            ) { entry ->
                val mediaId = entry.arguments?.getString("mediaId").orEmpty()
                PlaybackPictureInPictureBinding(enabled = playerPreferences.pictureInPictureEnabled) { _, pipAvailable ->
                    OfflinePlayerScreen(
                        mediaId = mediaId,
                        pictureInPictureAvailable = pipAvailable,
                        onBack = { navController.popBackStack() },
                    )
                }
            }
        }
        if (showToolbar) {
            MobileWebToolbar(
                dark = dark,
                onHome = { selectTab(MainTab.Home) },
                onSearch = {
                    selectTab(MainTab.Search)
                    navController.currentBackStackEntry?.savedStateHandle?.set("focus_search", true)
                },
                onToggleTheme = onToggleTheme,
            )
        }
        if (showBottomBar && showWorkspace) {
            Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = .30f)).clickable(onClick = { showWorkspace = false }))
            MobileWebQuickMenu(
                modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = dockContentInset + 3.dp),
                dark = dark,
                child = child,
                onToggleTheme = { onToggleTheme(); showWorkspace = false },
                onHistory = { showWorkspace = false; navController.navigate(HISTORY_ROUTE) },
                onCollections = { showWorkspace = false; navController.navigate(COLLECTIONS_ROUTE) },
                onSettings = { showWorkspace = false; navController.navigate(SETTINGS_ROUTE) },
                onScrollTop = if (currentRoute == MainTab.Home.route) ({ showWorkspace = false; scrollScope.launch { homeScroll.scrollToItem(0) }; Unit }) else null,
            )
        }
        if (showBottomBar) {
            Box(Modifier.align(Alignment.BottomCenter)) {
                HillsBottomDock {
                    MainTab.entries.forEach { item ->
                        WebMobileBottomBarItem(
                            item = item,
                            selected = selectedTab == item,
                            onClick = { selectTab(item) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    HillsPressable(
                        onClick = { showWorkspace = !showWorkspace },
                        role = Role.Button,
                        modifier = Modifier.size(44.dp)
                            .testTag("nowen-web-parity-quick-menu")
                            .clip(CircleShape)
                            .background(Brush.linearGradient(listOf(com.nowen.video.v2.core.designsystem.NowenColors.Brand, Color(0xFFBC449E))))
                            .then(Modifier.semantics { this.selected = showWorkspace }),
                    ) {
                        Icon(
                            if (showWorkspace) Icons.Default.Close else Icons.Default.AutoAwesome,
                            contentDescription = if (showWorkspace) tr("关闭快捷菜单", "Close shortcuts") else tr("打开快捷菜单", "Open shortcuts"),
                            tint = Color.White,
                            modifier = Modifier.align(Alignment.Center).size(21.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun WebMobileBottomBarItem(
    item: MainTab,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val contentColor = if (selected) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurfaceVariant
    val containerColor by animateColorAsState(
        targetValue = if (selected) MaterialTheme.colorScheme.primaryContainer else Color.Transparent,
        animationSpec = tween(NowenMotion.ContentEnterMs),
        label = "bottom_nav_selection",
    )
    val underline by animateDpAsState(
        targetValue = if (selected) 16.dp else 0.dp,
        animationSpec = spring(dampingRatio = .84f, stiffness = 470f),
        label = "nowen_dock_orbit",
    )
    HillsPressable(
        onClick = onClick,
        role = Role.Tab,
        modifier = modifier
            .padding(horizontal = 1.dp)
            .height(51.dp)
            .clip(RoundedCornerShape(NowenMobileMetrics.ControlRadius))
            .background(containerColor)
            .semantics { this.selected = selected },
    ) {
        // Keep all items the same size; selecting a tab must not change its layout.
        Column(
            modifier = Modifier.fillMaxSize(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Icon(
                if (selected) item.selectedIcon else item.icon,
                contentDescription = null,
                tint = contentColor,
                modifier = Modifier.size(17.dp),
            )
            Text(
                item.label,
                color = contentColor,
                fontSize = 10.sp,
                lineHeight = 13.sp,
                textAlign = TextAlign.Center,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Box(Modifier.padding(top = 2.dp).height(2.dp).size(width = underline, height = 2.dp)
                .background(if (selected) MaterialTheme.colorScheme.primary else Color.Transparent, CircleShape))
        }
    }
}

@Composable
private fun PlaybackPictureInPictureBinding(
    enabled: Boolean,
    content: @Composable (Boolean, Boolean) -> Unit,
) {
    val context = LocalContext.current
    val host = remember(context) { context.findPlaybackPictureInPictureHost() }
    val fallbackMode = remember { MutableStateFlow(false) }
    val inPictureInPictureMode by (host?.pictureInPictureMode ?: fallbackMode).collectAsState()

    val available = enabled && (host?.playbackPictureInPictureSupported == true)
    DisposableEffect(host, available) {
        host?.setPlaybackPictureInPictureActive(available)
        onDispose {
            host?.setPlaybackPictureInPictureActive(false)
        }
    }

    NowenTheme(darkTheme = true, atmosphere = false) {
        content(inPictureInPictureMode, available)
    }
}
