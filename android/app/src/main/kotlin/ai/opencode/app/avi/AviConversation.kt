package ai.opencode.app.avi

import ai.opencode.app.R
import ai.opencode.core.ui.OpenCodePrimaryButton
import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException

@Composable
internal fun ColumnScope.Conversation(chat: Chat, state: AviState, send: (Action) -> Unit) {
    val enabled = !state.busy && !state.disconnected
    fun run(op: String, id: String = chat.id) = send(Action.Run(Command(op, mapOf("id" to id))))
    Row(Modifier.horizontalScroll(rememberScrollState()), verticalAlignment = Alignment.CenterVertically) {
        if (chat.parent.isNotEmpty()) {
            Link(R.string.avi_parent, enabled) { run("open", chat.parent) }
        } else {
            if ("side-chats:create" in chat.methods) Link(R.string.avi_side, enabled) { run("side") }
            chat.sides.forEach { side ->
                TextButton({ run("open", side.id) }, enabled = enabled) { Text(side.title) }
            }
        }
        if (chat.running) {
            Text(stringResource(R.string.avi_running))
            if ("chat:stop" in chat.methods) Link(R.string.avi_stop, enabled) { run("stop") }
        }
    }
    LazyColumn(Modifier.weight(1f), reverseLayout = true, verticalArrangement = Arrangement.spacedBy(16.dp)) {
        items(chat.messages.asReversed(), key = { it.id }) { message ->
            Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                Text(message.role, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
                if (message.role == "assistant") {
                    AviMessageBody(message.text)
                } else {
                    SelectionContainer { Text(message.text) }
                }
            }
        }
    }
    if ("chat:send" in chat.methods && state.catalog != null) {
        Composer(chat, state.catalog, state.draft, enabled, send)
    }
}

@Composable
private fun Composer(chat: Chat, catalog: Catalog, draft: Draft, enabled: Boolean, send: (Action) -> Unit) {
    var showModels by remember { mutableStateOf(false) }
    var recorder by remember { mutableStateOf<AviAudio?>(null) }
    var failed by remember { mutableStateOf(false) }
    val selected = catalog.models.find { it.id == draft.model }
    val active = enabled && recorder == null
    val permission = rememberLauncherForActivityResult(RequestPermission()) { granted ->
        failed = !granted
        if (granted) recorder = AviAudio()
    }
    val context = LocalContext.current
    val latest by rememberUpdatedState(draft)
    fun edit(value: Draft) = send(Action.Edit(value))
    LifecycleResumeEffect(Unit) {
        onPauseOrDispose { recorder?.stop() }
    }
    LaunchedEffect(recorder) {
        val input = recorder ?: return@LaunchedEffect
        try {
            val audio = input.record(context)
            edit(latest.copy(audio = audio))
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            failed = true
        } finally {
            recorder = null
        }
    }
    HorizontalDivider()
    if (showModels) {
        ModelPicker(catalog, draft, selected, ::edit) { showModels = false }
    }
    if (failed) Text(stringResource(R.string.avi_mic_error), color = MaterialTheme.colorScheme.error)
    Row(Modifier.horizontalScroll(rememberScrollState()), verticalAlignment = Alignment.CenterVertically) {
        val permissions = mapOf(
            "read_only" to stringResource(R.string.avi_read),
            "ask_for_approval" to stringResource(R.string.avi_ask),
            "approve_for_me" to stringResource(R.string.avi_approve),
            "full_access" to stringResource(R.string.avi_full),
        )
        Choice(stringResource(R.string.avi_plus, permissions[draft.permission].orEmpty()), permissions, active) {
            edit(draft.copy(permission = it))
        }
        val modes = mapOf(
            "chat" to stringResource(R.string.avi_chat),
            "plan" to stringResource(R.string.avi_plan),
            "ultra" to stringResource(R.string.avi_ultra),
            "goal" to stringResource(R.string.avi_goal),
            "pursuit" to stringResource(R.string.avi_pursuit),
        ).filterKeys { it !in setOf("goal", "pursuit") || "goals:start" in chat.methods }
        Choice(modes[draft.mode] ?: stringResource(R.string.avi_mode), modes, active) { edit(draft.copy(mode = it)) }
        TextButton({ showModels = true }, enabled = active) {
            Text(selected?.label ?: stringResource(R.string.avi_model))
        }
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        OutlinedTextField(draft.text, { edit(draft.copy(text = it)) }, Modifier.weight(1f), enabled = enabled,
            placeholder = { Text(stringResource(R.string.avi_message)) }, maxLines = 4)
        OpenCodePrimaryButton(stringResource(R.string.avi_send), {
            send(Action.Run(draft.send(chat.id)))
        }, enabled = active && draft.canSend(chat, selected))
    }
    when {
        recorder != null -> Link(R.string.avi_recording) { recorder?.stop() }
        draft.audio.isNotEmpty() -> Link(R.string.avi_remove_audio, enabled) { edit(draft.copy(audio = "")) }
        selected?.audio == true -> Link(R.string.avi_record, enabled) { permission.launch(Manifest.permission.RECORD_AUDIO) }
    }
}

@Composable
private fun Choice(label: String, options: Map<String, String>, enabled: Boolean, onPick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        TextButton({ open = true }, enabled = enabled) { Text(label) }
        DropdownMenu(open, { open = false }) {
            options.forEach { (id, name) ->
                DropdownMenuItem(text = { Text(name) }, onClick = {
                    open = false
                    onPick(id)
                })
            }
        }
    }
}

@Composable
private fun ModelPicker(
    catalog: Catalog,
    draft: Draft,
    model: AviModel?,
    edit: (Draft) -> Unit,
    dismiss: () -> Unit,
) {
    val levels = catalog.levels
    val index = levels.indexOfFirst { it.model == draft.model && it.effort == draft.effort }
    var advanced by remember { mutableStateOf(index < 0) }
    androidx.compose.ui.window.Dialog(onDismissRequest = dismiss) {
        Surface(shape = ai.opencode.core.ui.OpenCodeShape.control) {
            Column(Modifier.verticalScroll(rememberScrollState()).padding(16.dp)) {
                Text(stringResource(R.string.avi_model), style = MaterialTheme.typography.titleLarge)
                if (levels.isNotEmpty()) {
                    val label = levels.getOrNull(index)?.id ?: stringResource(R.string.avi_custom)
                    Text(label)
                    if (levels.size > 1) {
                        Slider(
                            value = index.coerceAtLeast(0).toFloat(),
                            valueRange = 0f..levels.lastIndex.toFloat(),
                            steps = levels.size - 2,
                            onValueChange = {
                                val level = levels[it.roundToInt()]
                                edit(draft.copy(model = level.model, effort = level.effort))
                            },
                            modifier = Modifier.semantics { contentDescription = label },
                        )
                    }
                    if (index < 0) TextButton({
                        edit(draft.copy(model = levels.first().model, effort = levels.first().effort))
                    }) { Text(levels.first().id) }
                }
                Text(model?.label ?: stringResource(R.string.avi_pick_model))
                Link(R.string.avi_advanced) { advanced = !advanced }
                if (advanced) {
                    Choice(stringResource(R.string.avi_pick_model), catalog.models.associate { it.id to it.label }, true) {
                        edit(draft.copy(model = it, effort = ""))
                    }
                    val efforts = model?.efforts.orEmpty()
                    if (efforts.isNotEmpty()) {
                        val default = stringResource(R.string.avi_default)
                        val options = mapOf("" to default) + efforts.associateWith { it }
                        Choice(stringResource(R.string.avi_effort, draft.effort.ifEmpty { default }), options, true) {
                            edit(draft.copy(effort = it))
                        }
                    }
                }
                OpenCodePrimaryButton(stringResource(R.string.avi_done), dismiss)
            }
        }
    }
}
