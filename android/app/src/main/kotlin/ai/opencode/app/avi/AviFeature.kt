package ai.opencode.app.avi

import ai.opencode.app.R
import ai.opencode.core.store.Effect
import ai.opencode.core.store.Reduced
import ai.opencode.core.store.Reducer
import ai.opencode.core.strings.localized
import kotlinx.coroutines.CancellationException

internal enum class Page { Chats, Server, Conversation }

internal data class AviState(
    val page: Page = Page.Chats,
    val catalog: Catalog? = null,
    val methods: List<String> = emptyList(),
    val groups: List<Group> = emptyList(),
    val server: ServerInfo? = null,
    val chat: Chat? = null,
    val draft: Draft = Draft(),
    val drafts: Map<String, Draft> = emptyMap(),
    val busy: Boolean = false,
    val polling: Boolean = false,
    val queued: Command? = null,
    val disconnected: Boolean = false,
    val error: String? = null,
    val alerts: Boolean = false,
)

internal data class Draft(
    val text: String = "",
    val audio: String = "",
    val model: String = "",
    val effort: String = "",
    val permission: String = "ask_for_approval",
    val mode: String = "chat",
) {
    fun canSend(chat: Chat, selected: AviModel?): Boolean {
        if (selected == null || "chat:send" !in chat.methods) return false
        if (audio.isNotEmpty() && !selected.audio) return false
        if (mode == "goal" || mode == "pursuit") return "goals:start" in chat.methods && text.isNotBlank()
        return text.isNotBlank() || audio.isNotEmpty()
    }

    fun send(id: String) = Command("send", buildMap {
        put("id", id)
        put("text", text)
        put("model", model)
        put("effort", effort)
        put("permission", permission)
        put("mode", mode)
        if (audio.isNotEmpty()) put("audio", audio)
    })
}

internal sealed interface Action {
    class Run(val command: Command) : Action
    class Finished(val op: String, val result: Reply) : Action
    class Edit(val draft: Draft) : Action
    class Navigate(val page: Page) : Action
    class Alerts(val enabled: Boolean) : Action
}

internal class AviFeature(
    private val execute: suspend (Command) -> Reply,
    private val notify: (Notice) -> Unit,
) : Reducer<AviState, Action> {
    override fun reduce(state: AviState, action: Action): Reduced<AviState, Action> = when (action) {
        is Action.Alerts -> Reduced(state.copy(alerts = action.enabled))
        is Action.Edit -> Reduced(if (state.busy) state else state.copy(draft = action.draft))
        is Action.Navigate -> Reduced(state.copy(page = action.page))
        is Action.Run -> start(state, action.command)
        is Action.Finished -> {
            val reduced = finish(state, action.op, action.result)
            if (action.op == "tick" && state.queued != null) {
                val next = reduced.state.copy(queued = null, busy = false)
                if (next.disconnected && state.queued.op != "forget") Reduced(next) else start(next, state.queued)
            } else {
                reduced
            }
        }
    }

    private fun start(state: AviState, command: Command): Reduced<AviState, Action> {
        if (command.op == "server" && "server:info" !in state.methods) return Reduced(state)
        val tick = command.op == "tick"
        if (state.busy || (tick && (state.polling || state.catalog == null))) return Reduced(state)
        if (state.polling) return Reduced(state.copy(queued = command, busy = true))
        val next = if (tick) state.copy(polling = true) else state.copy(busy = true, error = null)
        return Reduced(next, Effect.run { send ->
            val result = try {
                execute(command)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                Reply(error = localized(R.string.avi_failed))
            }
            send(Action.Finished(command.op, result))
        })
    }

    private fun finish(state: AviState, op: String, result: Reply): Reduced<AviState, Action> {
        val base = if (op == "tick") state.copy(polling = false) else state.copy(busy = false)
        if (result.error != null) {
            return Reduced(base.copy(error = result.error, disconnected = op == "tick" || base.disconnected))
        }
        if (op == "forget") return Reduced(AviState())
        if (op in listOf("restore", "pair", "connect")) {
            return Reduced(AviState(catalog = result.catalog, methods = result.methods.orEmpty(), groups = result.groups.orEmpty()))
        }
        val methods = result.methods ?: base.methods
        if (state.alerts && "sidebar:status" in methods) result.notifications.forEach(notify)
        val canShowServer = "server:info" in methods
        val next = base.copy(
            server = base.server.takeIf { canShowServer },
            page = if (base.page == Page.Server && !canShowServer) Page.Chats else base.page,
            methods = methods,
            disconnected = false,
            error = if (base.disconnected) null else base.error,
            catalog = result.catalog ?: base.catalog,
            groups = result.groups ?: base.groups,
            chat = result.chat?.takeIf { op != "tick" || it.id == base.chat?.id } ?: base.chat,
        )
        if (op == "server" && canShowServer) return Reduced(next.copy(page = Page.Server, server = result.server))
        if (op == "send") return Reduced(next.copy(draft = state.draft.copy(text = "", audio = "")))
        val chat = result.chat ?: return Reduced(next)
        if (op == "tick") return Reduced(next)
        val draft = Draft(
            model = chat.model.ifEmpty { next.catalog?.model.orEmpty() },
            effort = chat.effort,
            mode = chat.mode.ifEmpty { "chat" },
            permission = chat.permission.ifEmpty { "ask_for_approval" },
        )
        if (chat.id == state.chat?.id) return Reduced(next.copy(page = Page.Conversation))
        val drafts = (state.drafts - chat.id).toMutableMap()
        if (state.chat != null && (state.draft.text.isNotEmpty() || state.draft.audio.isNotEmpty())) {
            drafts[state.chat.id] = state.draft
        }
        return Reduced(next.copy(page = Page.Conversation, draft = state.drafts[chat.id] ?: draft, drafts = drafts))
    }
}
