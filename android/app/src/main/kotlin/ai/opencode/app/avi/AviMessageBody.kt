package ai.opencode.app.avi

import ai.opencode.app.R
import ai.opencode.core.dependencies.PasteboardClient
import ai.opencode.core.dependencies.dependency
import ai.opencode.feature.transcript.LocalTranscriptRowContext
import ai.opencode.feature.transcript.TranscriptAction
import ai.opencode.feature.transcript.TranscriptDisclosureState
import ai.opencode.feature.transcript.TranscriptRowContext
import ai.opencode.feature.transcript.markdown.OpenCodeMarkdownBlock
import ai.opencode.feature.transcript.markdown.ui.MarkdownBlocksView
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import avi.Avi
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONException

private data class Point(val label: String, val display: String, val fraction: Float)

private class Visual(
    val kind: String,
    val text: String,
    val style: String,
    val title: String,
    val children: List<Visual>,
    val points: List<Point>,
) {
    val markdown = if (kind == "markdown") OpenCodeMarkdownBlock.blocks(text) else emptyList()
}

private fun JSONArray.visuals(): List<Visual> = List(length()) { index ->
    val block = getJSONObject(index)
    val points = block.optJSONArray("points")
    Visual(
        kind = block.getString("kind"),
        text = block.getString("text"),
        style = block.getString("style"),
        title = block.getString("title"),
        children = block.optJSONArray("children")?.visuals().orEmpty(),
        points = if (points == null) emptyList() else List(points.length()) { position ->
            val item = points.getJSONObject(position)
            Point(item.getString("label"), item.getString("display"), item.getDouble("fraction").toFloat())
        },
    )
}

@Composable
internal fun AviMessageBody(text: String) {
    var blocks by remember { mutableStateOf<List<Visual>?>(null) }
    LaunchedEffect(text) {
        blocks = withContext(Dispatchers.Default) {
            try {
                JSONArray(Avi.visualize(text)).visuals()
            } catch (_: JSONException) {
                emptyList()
            }
        }
    }
    val current = blocks ?: return
    if (current.isEmpty()) {
        SelectionContainer { Text(text) }
        return
    }
    val scope = rememberCoroutineScope()
    val context = remember(scope) {
        val clipboard = dependency(PasteboardClient)
        TranscriptRowContext(
            server = null,
            sessionID = null,
            directory = null,
            disclosure = TranscriptDisclosureState(),
            imagePreviews = false,
            send = { action ->
                if (action is TranscriptAction.CopyTextTapped) scope.launch { clipboard.setString(action.text) }
            },
        )
    }
    CompositionLocalProvider(LocalTranscriptRowContext provides context) {
        Visuals(current)
    }
}

@Composable
private fun Visuals(blocks: List<Visual>) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        blocks.forEach { block ->
            if (block.kind == "markdown") {
                if (block.markdown.isEmpty() || block.markdown.any { it.kind is OpenCodeMarkdownBlock.Kind.Image }) {
                    SelectionContainer { Text(block.text) }
                } else {
                    MarkdownBlocksView(block.markdown)
                }
            } else {
                key(block.kind, block.title, block.text) { VisualCard(block) }
            }
        }
    }
}

@Composable
private fun VisualCard(block: Visual) {
    val colors = MaterialTheme.colorScheme
    val accent = when (block.style) {
        "danger", "P0", "P1" -> colors.error
        "warning", "P2" -> Color(0xFFD79324)
        "success" -> Color(0xFF279B68)
        else -> colors.primary
    }
    Column(
        Modifier.fillMaxWidth().background(accent.copy(alpha = .09f), RoundedCornerShape(12.dp)).padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (block.title.isNotEmpty() && block.kind != "aside") Text(block.title, fontWeight = FontWeight.SemiBold)
        when (block.kind) {
            "avi-chart" -> Chart(block, accent)
            "avi-tabs" -> {
                var selected by remember(block.children.size) { mutableIntStateOf(0) }
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    block.children.forEachIndexed { index, tab ->
                        FilterChip(selected == index, { selected = index }, { Text(tab.title) })
                    }
                }
                key(selected) { Visuals(block.children[selected].children) }
            }
            "aside", "secret" -> {
                var expanded by remember { mutableStateOf(false) }
                val label = if (expanded) R.string.avi_body_hide else R.string.avi_body_show
                TextButton(onClick = { expanded = !expanded }) {
                    Text(listOf(stringResource(label), block.title).filter { it.isNotEmpty() }.joinToString(" · "))
                }
                if (expanded) {
                    if (block.kind == "secret") SelectionContainer { Text(block.text) } else Visuals(block.children)
                }
            }
            "avi-copy" -> {
                val context = LocalTranscriptRowContext.current
                var copied by remember { mutableStateOf(false) }
                SelectionContainer { Text(block.text, fontFamily = FontFamily.Monospace) }
                TextButton(onClick = {
                    context.send(TranscriptAction.CopyTextTapped(block.text))
                    copied = true
                }) { Text(stringResource(if (copied) R.string.avi_body_copied else R.string.avi_body_copy)) }
            }
            "avi-diff" -> SelectionContainer {
                Column(Modifier.horizontalScroll(rememberScrollState())) {
                    block.text.lineSequence().forEach { line ->
                        val color = when (line.firstOrNull()) {
                            '+' -> Color(0xFF279B68)
                            '-' -> colors.error
                            '@' -> accent
                            else -> colors.onSurface
                        }
                        Text(line, color = color, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            "avi-file-mention", "avi-tab" -> Visuals(block.children)
            else -> {
                if (block.style.isNotEmpty()) Text(block.style.uppercase(), color = accent, style = MaterialTheme.typography.labelMedium)
                SelectionContainer { Text(block.text) }
            }
        }
    }
}

@Composable
private fun Chart(block: Visual, accent: Color) {
    val points = block.points
    val pie = block.style == "pie"
    val palette = points.indices.map { Color.hsv((210f + it * 137.5f) % 360f, .65f, .85f) }
    if (pie || block.style == "line") {
        Canvas(Modifier.fillMaxWidth().height(144.dp).padding(6.dp)) {
            if (pie) {
                val side = size.minDimension
                val origin = center - Offset(side / 2, side / 2)
                var angle = -90f
                points.forEachIndexed { index, point ->
                    val sweep = point.fraction * 360f
                    drawArc(palette[index], angle, sweep, true, origin, Size(side, side))
                    angle += sweep
                }
            } else {
                val positions = points.mapIndexed { index, point ->
                    val x = if (points.size == 1) center.x else size.width * index / points.lastIndex
                    Offset(x, size.height * (1 - point.fraction))
                }
                positions.zipWithNext { start, end -> drawLine(accent, start, end, 2.dp.toPx()) }
                positions.forEach { drawCircle(accent, 4.dp.toPx(), it) }
            }
        }
    }
    points.forEachIndexed { index, point ->
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (pie) Box(Modifier.size(10.dp).background(palette[index], CircleShape))
            Text(point.label, Modifier.weight(1f))
            Text(point.display, fontWeight = FontWeight.Medium)
        }
        if (block.style == "progress" || block.style == "bar") {
            Box(Modifier.fillMaxWidth().background(accent.copy(alpha = .12f), CircleShape)) {
                Box(Modifier.fillMaxWidth(point.fraction).height(if (block.style == "bar") 12.dp else 6.dp).background(accent, CircleShape))
            }
        }
    }
}
