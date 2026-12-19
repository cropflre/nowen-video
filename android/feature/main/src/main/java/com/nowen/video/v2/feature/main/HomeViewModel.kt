package com.nowen.video.v2.feature.main

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.nowen.video.v2.core.data.MobileWebParityRepository
import com.nowen.video.v2.core.data.ServerSessionStore
import com.nowen.video.v2.core.model.MobileWebHomeContent
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class HomeUiState(
    val loading: Boolean = true,
    val refreshing: Boolean = false,
    val content: MobileWebHomeContent = MobileWebHomeContent(),
    val error: String? = null,
)

@HiltViewModel
class HomeViewModel @Inject constructor(
    private val parityRepository: MobileWebParityRepository,
    val store: ServerSessionStore,
) : ViewModel() {
    private val _state = MutableStateFlow(HomeUiState())
    val state: StateFlow<HomeUiState> = _state

    init {
        load(false)
    }

    fun refresh() = load(true)

    private fun load(refresh: Boolean) {
        viewModelScope.launch {
            _state.update {
                it.copy(
                    loading = !refresh && it.content.isEmpty,
                    refreshing = refresh,
                    error = null,
                )
            }
            parityRepository.home()
                .onSuccess { content ->
                    _state.value = HomeUiState(
                        loading = false,
                        refreshing = false,
                        content = content,
                    )
                }
                .onFailure { error ->
                    _state.update {
                        it.copy(
                            loading = false,
                            refreshing = false,
                            error = error.message ?: "首页加载失败",
                        )
                    }
                }
        }
    }
}
