package com.nowen.video.v2.core.designsystem

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import kotlin.math.roundToInt
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import androidx.compose.ui.layout.ContentScale

object HillsMetrics {
    val gutter = 20.dp
    val sectionGap = 28.dp
    val dockHeight = 66.dp
    val dockBottomGap = 10.dp
    val imageRadius = 14.dp
    val panelRadius = 16.dp
    val controlHeight = 48.dp
}

@Composable
fun HillsScreen(
    modifier: Modifier = Modifier,
    top: @Composable (() -> Unit)? = null,
    content: @Composable (PaddingValues) -> Unit,
) {
    Column(
        modifier.fillMaxSize()
            .nowenAtmosphere()
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
    ) {
        top?.let {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .background(MaterialTheme.colorScheme.surface.copy(alpha = .94f)),
            ) { it() }
        }
        Box(Modifier.fillMaxWidth().weight(1f)) {
            content(PaddingValues(top = if (top == null) 0.dp else 12.dp))
        }
    }
}

@Composable
fun HillsTopBar(
    title: String,
    subtitle: String? = null,
    navigationIcon: ImageVector? = null,
    onNavigate: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 64.dp)
            .padding(horizontal = HillsMetrics.gutter, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (navigationIcon != null && onNavigate != null) {
            HillsPressable(
                onClick = onNavigate,
                role = Role.Button,
                modifier = Modifier.size(NowenMobileMetrics.TouchTarget).clip(CircleShape),
            ) {
                Icon(navigationIcon, contentDescription = "返回", tint = MaterialTheme.colorScheme.onSurface, modifier = Modifier.align(Alignment.Center))
            }
            Spacer(Modifier.width(10.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(
                title,
                color = MaterialTheme.colorScheme.onSurface,
                fontWeight = FontWeight.Bold,
                style = MaterialTheme.typography.titleLarge,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (!subtitle.isNullOrBlank()) {
                Text(subtitle, color = MaterialTheme.colorScheme.onSurfaceVariant, style = androidx.compose.material3.MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        actions()
    }
}

@Composable
fun HillsState(
    title: String,
    message: String,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier.padding(horizontal = HillsMetrics.gutter),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(title, color = MaterialTheme.colorScheme.onSurface, style = androidx.compose.material3.MaterialTheme.typography.titleLarge)
        Text(message, color = MaterialTheme.colorScheme.onSurfaceVariant, style = androidx.compose.material3.MaterialTheme.typography.bodyLarge)
        if (actionLabel != null && onAction != null) {
            HillsPrimaryAction(actionLabel, onClick = onAction)
        }
    }
}

@Composable
fun HillsPrimaryAction(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    containerColor: Color = Color.Unspecified,
    contentColor: Color = Color.White,
    enabled: Boolean = true,
) {
    val fill = if (containerColor == Color.Unspecified) {
        Brush.linearGradient(listOf(NowenColors.Brand, NowenColors.ActionEnd).map { it.copy(alpha = if (enabled) 1f else .42f) })
    } else {
        SolidColor(if (enabled) containerColor else containerColor.copy(alpha = .42f))
    }
    HillsPressable(
        onClick = onClick,
        enabled = enabled,
        role = Role.Button,
        modifier = modifier
            .heightIn(min = HillsMetrics.controlHeight)
            .clip(RoundedCornerShape(18.dp))
            .background(fill),
    ) {
        val resolvedContentColor = if (enabled) contentColor else contentColor.copy(alpha = 0.62f)
        Row(
            Modifier.align(Alignment.Center).padding(horizontal = 8.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) {
                Icon(icon, null, tint = resolvedContentColor)
                Spacer(Modifier.width(8.dp))
            }
            Text(label, color = resolvedContentColor, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
        }
    }
}

@Composable
fun HillsSecondaryAction(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
) {
    HillsPressable(
        onClick = onClick,
        enabled = enabled,
        role = Role.Button,
        modifier = modifier
            .heightIn(min = HillsMetrics.controlHeight)
            .clip(RoundedCornerShape(16.dp))
            .background(MaterialTheme.colorScheme.surfaceVariant),
    ) {
        Row(
            Modifier.align(Alignment.Center).padding(horizontal = 8.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) {
                Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.width(8.dp))
            }
            Text(
                label,
                color = if (enabled) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = .55f),
                fontWeight = FontWeight.Medium,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
fun HillsToggle(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val trackColor by animateColorAsState(
        targetValue = when {
            !enabled -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f)
            checked -> MaterialTheme.colorScheme.primary
            else -> MaterialTheme.colorScheme.outline.copy(alpha = 0.72f)
        },
        animationSpec = tween(NowenMotion.ContentEnterMs),
        label = "switch_track",
    )
    val thumbOffset = animateDpAsState(
        targetValue = if (checked) 23.dp else 3.dp,
        animationSpec = tween(NowenMotion.ContentEnterMs),
        label = "switch_thumb",
    )
    Box(
        modifier = modifier
            .size(NowenMobileMetrics.TouchTarget)
            .clip(CircleShape)
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                onValueChange = onCheckedChange,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.size(width = 48.dp, height = 28.dp)
                .background(trackColor, CircleShape),
        ) {
            Box(
                modifier = Modifier
                    .align(Alignment.CenterStart)
                    .offset { IntOffset(thumbOffset.value.roundToPx(), 0) }
                    .size(22.dp)
                    .background(
                        if (enabled) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.38f),
                        CircleShape,
                    ),
            )
        }
    }
}

@Composable
fun HillsDiscreteDragRail(
    options: List<Pair<String, String>>,
    selected: String,
    onPreview: (String) -> Unit,
    onCommit: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (options.isEmpty()) return

    var size by remember { mutableStateOf(IntSize.Zero) }
    val selectedIndex = options.indexOfFirst { it.first == selected }.coerceAtLeast(0)
    val lastIndex = options.lastIndex.coerceAtLeast(1)
    var draftFraction by remember(selected, options) {
        mutableStateOf(selectedIndex.toFloat() / lastIndex)
    }
    val index = (draftFraction.coerceIn(0f, 1f) * lastIndex)
        .roundToInt()
        .coerceIn(0, options.lastIndex)
    val selectedLabel = options[index].second
    val fractionFromX: (Float) -> Float = { x ->
        if (size.width <= 0) selectedIndex.toFloat() / lastIndex
        else (x / size.width.toFloat()).coerceIn(0f, 1f)
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .height(64.dp)
            .onSizeChanged { size = it }
            .semantics {
                contentDescription = "${options.first().second}至${options.last().second}"
                stateDescription = "当前值 $selectedLabel，共 ${options.size} 个位置"
            }
            .pointerInput(options) {
                var gestureFraction = selectedIndex.toFloat() / lastIndex
                detectHorizontalDragGestures(
                    onDragStart = { offset ->
                        gestureFraction = fractionFromX(offset.x)
                        draftFraction = gestureFraction
                        val previewIndex = (gestureFraction * lastIndex).roundToInt()
                            .coerceIn(0, options.lastIndex)
                        onPreview(options[previewIndex].first)
                    },
                    onHorizontalDrag = { change, _ ->
                        change.consume()
                        gestureFraction = fractionFromX(change.position.x)
                        draftFraction = gestureFraction
                        val previewIndex = (gestureFraction * lastIndex).roundToInt()
                            .coerceIn(0, options.lastIndex)
                        onPreview(options[previewIndex].first)
                    },
                    onDragEnd = {
                        val commitIndex = (gestureFraction * lastIndex).roundToInt()
                            .coerceIn(0, options.lastIndex)
                        draftFraction = commitIndex.toFloat() / lastIndex
                        onCommit(options[commitIndex].first)
                    },
                    onDragCancel = {
                        gestureFraction = selectedIndex.toFloat() / lastIndex
                        draftFraction = gestureFraction
                        onPreview(selected)
                    },
                )
            },
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().height(36.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            options.forEachIndexed { itemIndex, (_, label) ->
                Text(
                    text = label,
                    color = if (itemIndex == index) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                    fontWeight = if (itemIndex == index) FontWeight.SemiBold else FontWeight.Normal,
                )
            }
        }
        Box(
            modifier = Modifier.fillMaxWidth().height(28.dp),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .align(Alignment.Center)
                    .background(MaterialTheme.colorScheme.outlineVariant),
            )
            Box(
                modifier = Modifier
                    .size(16.dp)
                    .align(Alignment.CenterStart)
                    .offset {
                        IntOffset(
                            x = ((size.width - 16) * draftFraction.coerceIn(0f, 1f))
                                .roundToInt(),
                            y = 0,
                        )
                    }
                    .background(MaterialTheme.colorScheme.primary, CircleShape),
            )
        }
    }
}

@Composable
fun HillsChoiceRail(
    options: List<Pair<String, String>>,
    selected: String,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier.horizontalScroll(rememberScrollState()).selectableGroup(),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        options.forEach { (key, label) ->
            val active = key == selected
            val textColor by animateColorAsState(
                targetValue = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                animationSpec = tween(NowenMotion.ContentEnterMs),
                label = "rail_selection",
            )
            Box(
                modifier = Modifier
                    .defaultMinSize(minWidth = NowenMobileMetrics.TouchTarget, minHeight = NowenMobileMetrics.TouchTarget)
                    .clip(RoundedCornerShape(8.dp))
                    .selectable(selected = active, role = Role.Tab, onClick = { onSelect(key) })
                    .padding(horizontal = 6.dp, vertical = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Text(label, color = textColor, fontWeight = FontWeight.Medium)
                    Spacer(Modifier.height(7.dp))
                    Box(Modifier.width(28.dp).height(3.dp).background(if (active) textColor else Color.Transparent))
                }
            }
        }
    }
}

@Composable
fun HillsTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    singleLine: Boolean = true,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    leadingIcon: ImageVector? = null,
) {
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val scheme = MaterialTheme.colorScheme
    val shape = RoundedCornerShape(HillsMetrics.panelRadius)
    BasicTextField(
        value = value,
        interactionSource = interaction,
        cursorBrush = SolidColor(scheme.primary),
        onValueChange = onValueChange,
        singleLine = singleLine,
        visualTransformation = visualTransformation,
        keyboardOptions = keyboardOptions,
        textStyle = androidx.compose.material3.MaterialTheme.typography.bodyLarge.copy(color = MaterialTheme.colorScheme.onSurface),
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = HillsMetrics.controlHeight)
            .clip(shape)
            .background(scheme.surfaceVariant)
            .border(1.dp, if (focused) scheme.primary else scheme.outlineVariant, shape)
            .padding(horizontal = 16.dp, vertical = 14.dp),
        decorationBox = { inner ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (leadingIcon != null) {
                    Icon(leadingIcon, null, tint = scheme.primary, modifier = Modifier.size(19.dp))
                    Spacer(Modifier.width(10.dp))
                }
                Box(Modifier.weight(1f)) {
                    if (value.isBlank()) Text(placeholder, color = scheme.onSurfaceVariant)
                    inner()
                }
            }
        },
    )
}

@Composable
fun HillsPoster(
    title: String,
    subtitle: String?,
    imageUrl: String?,
    progress: Float = 0f,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier = modifier.width(112.dp)) {
        HillsPressable(onClick = onClick, modifier = Modifier.fillMaxWidth()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .aspectRatio(2f / 3f)
                    .clip(RoundedCornerShape(HillsMetrics.imageRadius))
                    .background(MaterialTheme.colorScheme.surfaceVariant),
            ) {
                AsyncImage(
                    model = imageUrl,
                    contentDescription = title,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
                if (progress > 0f) {
                    Box(
                        modifier = Modifier
                            .align(Alignment.BottomStart)
                            .fillMaxWidth(progress.coerceIn(0f, 1f))
                            .height(3.dp)
                            .background(MaterialTheme.colorScheme.primary),
                    )
                }
            }
        }
        Spacer(Modifier.height(7.dp))
        Text(title, color = MaterialTheme.colorScheme.onSurface, maxLines = 1, overflow = TextOverflow.Ellipsis, style = androidx.compose.material3.MaterialTheme.typography.titleMedium)
        if (!subtitle.isNullOrBlank()) Text(subtitle, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis, style = androidx.compose.material3.MaterialTheme.typography.bodyMedium)
    }
}

@Composable
fun HillsBottomDock(content: @Composable RowScope.() -> Unit) {
    Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 10.dp, vertical = HillsMetrics.dockBottomGap)) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(HillsMetrics.dockHeight)
                .clip(RoundedCornerShape(24.dp))
                .background(Brush.linearGradient(listOf(MaterialTheme.colorScheme.surface, MaterialTheme.colorScheme.surfaceVariant)))
                .border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(24.dp))
                .selectableGroup()
                .padding(7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceEvenly,
            content = content,
        )
    }
}
