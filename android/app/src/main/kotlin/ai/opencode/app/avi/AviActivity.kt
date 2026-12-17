package ai.opencode.app.avi

import ai.opencode.app.R
import ai.opencode.core.store.Store
import ai.opencode.core.store.collectState
import ai.opencode.core.ui.OpenCodeAppTheme
import ai.opencode.core.ui.OpenCodePrimaryButton
import ai.opencode.feature.settings.servers.PairingScannerView
import ai.opencode.feature.system.R as SystemR
import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.pm.PackageManager
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

class AviActivity : ComponentActivity() {
    private val bridge = AviBridge()
    private val store = Store(AviState(), AviFeature(bridge::execute, ::post))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        store.send(Action.Run(Command("restore")))
        setContent {
            OpenCodeAppTheme {
                val state by store.collectState()
                Surface(Modifier.fillMaxSize()) {
                    Workspace(state, store::send, ::finish)
                }
                LaunchedEffect(state.catalog != null) {
                    if (state.catalog != null) {
                        while (true) {
                            delay(1000)
                            store.send(Action.Run(Command("tick")))
                        }
                    }
                }
            }
        }
    }

    private fun post(notice: Notice) {
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val manager = getSystemService(NotificationManager::class.java) ?: return
        val channel = "avi-chat"
        manager.createNotificationChannel(NotificationChannel(channel, getString(R.string.avi_name), NotificationManager.IMPORTANCE_DEFAULT))
        val title = when (notice.kind) {
            "approval" -> R.string.avi_approval
            "input" -> R.string.avi_input
            "completed" -> R.string.avi_complete
            else -> return
        }
        val notification = Notification.Builder(this, channel)
            .setSmallIcon(SystemR.drawable.ic_opencode_mark)
            .setContentTitle(getString(title))
            .setContentText(notice.title)
            .setSubText(if (notice.kind == "completed") null else "Avi Desktop")
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setAutoCancel(true)
            .build()
        manager.notify("avi:${notice.id}", 1, notification)
    }

    override fun onDestroy() {
        store.close()
        bridge.close()
        super.onDestroy()
    }
}

@Composable
internal fun Workspace(state: AviState, send: (Action) -> Unit, exit: () -> Unit) {
    val back = { if (state.page == Page.Chats) exit() else send(Action.Navigate(Page.Chats)) }
    BackHandler(state.page != Page.Chats, back)
    Column(Modifier.safeDrawingPadding().imePadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        Row(
            Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TextButton(onClick = back) {
                Text(stringResource(if (state.page == Page.Chats) R.string.avi_exit else R.string.avi_chats))
            }
            val title = when (state.page) {
                Page.Chats -> stringResource(R.string.avi_name)
                Page.Server -> stringResource(R.string.avi_server)
                Page.Conversation -> state.chat?.title.orEmpty()
            }
            Text(title, Modifier.weight(1f).semantics { heading() }, maxLines = 2, style = MaterialTheme.typography.titleMedium)
            if (state.busy) CircularProgressIndicator(Modifier.size(24.dp))
        }
        state.error?.let {
            Text(it, Modifier.padding(12.dp).semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error)
        }
        if (state.disconnected) {
            Link(R.string.avi_retry, !state.polling) { send(Action.Run(Command("tick"))) }
        }
        if (state.catalog == null) {
            Connect(state, send)
        } else {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                val wide = maxWidth >= 960.dp
                Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.Center) {
                    if (wide || state.page == Page.Chats) {
                        Box(Modifier.widthIn(max = if (wide) 320.dp else 720.dp).fillMaxWidth()) {
                            Sidebar(state, send)
                        }
                    }
                    Box(Modifier.weight(1f), contentAlignment = Alignment.TopCenter) {
                        Column(Modifier.widthIn(max = 720.dp).fillMaxSize().padding(horizontal = 16.dp)) {
                            when (state.page) {
                                Page.Server -> state.server?.let { Server(it) }
                                Page.Conversation -> state.chat?.let { key(it.id) { Conversation(it, state, send) } }
                                Page.Chats -> if (wide) Text(stringResource(R.string.avi_pick))
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Connect(state: AviState, send: (Action) -> Unit) {
    var scanning by remember { mutableStateOf(false) }
    var qr by remember { mutableStateOf("") }
    var origin by remember { mutableStateOf("") }
    var key by remember { mutableStateOf("") }
    if (scanning) {
        BackHandler { scanning = false }
        PairingScannerView(onScanned = {
            qr = it
            scanning = false
        }, onCancel = { scanning = false })
        return
    }
    Column(
        Modifier.widthIn(max = 480.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(stringResource(R.string.avi_pair_help))
        OpenCodePrimaryButton(stringResource(R.string.avi_scan), { scanning = true }, enabled = !state.busy)
        if (qr.isNotEmpty()) {
            val target = pairingOrigin(qr)
            if (target == null) {
                Text(stringResource(R.string.avi_invalid))
            } else {
                Text(stringResource(R.string.avi_confirm, target))
                OpenCodePrimaryButton(stringResource(R.string.avi_pair), {
                    send(Action.Run(Command("pair", mapOf("qr" to qr))))
                    qr = ""
                }, enabled = !state.busy)
            }
        }
        HorizontalDivider()
        val target = origin.trim().trimEnd('/')
        OutlinedTextField(origin, { origin = it }, Modifier.fillMaxWidth(), singleLine = true,
            label = { Text(stringResource(R.string.avi_origin)) }, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
        OutlinedTextField(key, { key = it }, Modifier.fillMaxWidth(), singleLine = true,
            label = { Text(stringResource(R.string.avi_key)) }, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            visualTransformation = PasswordVisualTransformation())
        OpenCodePrimaryButton(stringResource(R.string.avi_connect), {
            send(Action.Run(Command("connect", mapOf("origin" to target, "token" to key.trim()))))
            key = ""
        }, enabled = !state.busy && validOrigin(target) && key.isNotBlank())
        if (state.error != null) {
            Link(R.string.avi_retry, !state.busy) { send(Action.Run(Command("restore"))) }
            Link(R.string.avi_forget, !state.busy) { send(Action.Run(Command("forget"))) }
        }
    }
}

@Composable
internal fun Link(label: Int, enabled: Boolean = true, onClick: () -> Unit) {
    TextButton(enabled = enabled, onClick = onClick) { Text(stringResource(label)) }
}

@Composable
private fun Sidebar(state: AviState, send: (Action) -> Unit) {
    val permission = rememberLauncherForActivityResult(RequestPermission()) { send(Action.Alerts(it)) }
    val enabled = !state.busy && !state.disconnected
    val canCreate = "conversations:create" in state.methods
    fun run(command: Command) = send(Action.Run(command))
    LazyColumn(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
        item {
            Row(Modifier.horizontalScroll(rememberScrollState())) {
                if ("server:info" in state.methods) Link(R.string.avi_server, enabled) { run(Command("server")) }
                Link(R.string.avi_refresh, enabled) { run(Command("refresh")) }
                if ("sidebar:status" in state.methods) {
                    Link(if (state.alerts) R.string.avi_mute else R.string.avi_alerts) {
                        if (state.alerts) send(Action.Alerts(false)) else permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                    }
                }
            }
            if (canCreate) OpenCodePrimaryButton(stringResource(R.string.avi_new), {
                run(Command("create", mapOf("path" to "")))
            }, enabled = enabled)
        }
        state.groups.forEach { group ->
            item {
                HorizontalDivider(Modifier.padding(vertical = 8.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(group.title, Modifier.weight(1f).semantics { heading() }, style = MaterialTheme.typography.titleSmall)
                    if (!group.bots && canCreate) Link(R.string.avi_new, enabled) {
                        run(Command("create", mapOf("path" to group.path)))
                    }
                }
            }
            items(group.items) { thread ->
                TextButton({ run(Command("open", mapOf("id" to thread.id))) }, Modifier.fillMaxWidth(), enabled = enabled) {
                    Text(thread.title, Modifier.fillMaxWidth())
                }
            }
        }
        item { Link(R.string.avi_forget, !state.busy) { run(Command("forget")) } }
    }
}

@Composable
private fun Server(info: ServerInfo) {
    LazyColumn(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item { Heading(R.string.avi_profiles) }
        items(info.profiles) { profile ->
            val status = stringResource(if (profile.running) R.string.avi_running else R.string.avi_stopped)
            Text(stringResource(if (profile.id == info.activeProfileId) R.string.avi_active else R.string.avi_status, profile.name, status))
        }
        item { Heading(R.string.avi_mcp) }
        items(info.mcpServers) {
            val status = if (it.enabled) it.status else stringResource(R.string.avi_disabled)
            Text(stringResource(R.string.avi_tools, it.name, status, it.toolCount))
        }
        item { Heading(R.string.avi_skills) }
        items(info.skills) {
            Text(stringResource(if (it.userInvocable) R.string.avi_invocable else R.string.avi_status, it.name, it.scope))
        }
    }
}

@Composable
private fun Heading(label: Int) {
    Text(stringResource(label), Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
}
