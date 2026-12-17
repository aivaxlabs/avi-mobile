package ai.opencode.app.avi

import ai.opencode.core.sharing.SharedKey
import ai.opencode.core.sharing.shared
import avi.Avi
import avi.Client
import java.net.URI
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class AviModel(val id: String, val label: String, val efforts: List<String>, val audio: Boolean)

@Serializable
internal data class Level(val id: String, val model: String, val effort: String)

@Serializable
internal data class Catalog(val models: List<AviModel>, val levels: List<Level>, val model: String)

@Serializable
internal data class ThreadItem(val id: String, val title: String)

@Serializable
internal data class Group(val title: String, val path: String, val bots: Boolean, val items: List<ThreadItem>)

@Serializable
internal data class Message(val id: String, val role: String, val text: String)

@Serializable
internal data class Chat(
    val id: String,
    val title: String,
    val parent: String,
    val sides: List<ThreadItem>,
    val methods: List<String>,
    val messages: List<Message>,
    val running: Boolean,
    val model: String,
    val effort: String,
    val mode: String,
    val permission: String,
)

@Serializable
internal data class Profile(val id: String, val name: String, val running: Boolean)

@Serializable
internal data class Mcp(val name: String, val status: String, val enabled: Boolean, val toolCount: Int)

@Serializable
internal data class Skill(val name: String, val scope: String, val userInvocable: Boolean)

@Serializable
internal data class ServerInfo(
    val activeProfileId: String,
    val profiles: List<Profile>,
    val mcpServers: List<Mcp>,
    val skills: List<Skill>,
)

@Serializable
internal data class Notice(val id: String, val title: String, val kind: String)

@Serializable
internal class Reply(
    val error: String? = null,
    val catalog: Catalog? = null,
    val methods: List<String>? = null,
    val groups: List<Group>? = null,
    val chat: Chat? = null,
    val server: ServerInfo? = null,
    val notifications: List<Notice> = emptyList(),
    val origin: String? = null,
    val token: String? = null,
)

@Serializable
internal class Credentials(val origin: String, val token: String)

@Serializable
private class PairCode(val type: String, val version: Int, val origin: String, val code: String)

internal fun validOrigin(origin: String): Boolean = runCatching {
    val uri = URI(origin)
    uri.scheme == "https" && uri.host != null && uri.rawUserInfo == null &&
        uri.rawPath.isEmpty() && uri.rawQuery == null && uri.rawFragment == null &&
        uri.toASCIIString() == origin && (uri.port == -1 || uri.port in 1..65535)
}.getOrDefault(false)

internal fun pairingOrigin(raw: String): String? = runCatching {
    require(raw.length <= 4096)
    val qr = Json.decodeFromString<PairCode>(raw)
    require(qr.type == "avi-app" && qr.version == 1 && validOrigin(qr.origin))
    require(qr.code.matches(Regex("[a-zA-Z0-9_-]{32}")))
    qr.origin
}.getOrNull()

internal class Command(val op: String, val fields: Map<String, String> = emptyMap())

internal class AviBridge {
    private val lock = Mutex()
    private val json = Json { ignoreUnknownKeys = true }
    private val saved by lazy { shared(SharedKey.keychain<Credentials?>("avi-connection", null)) }
    private var client: Client? = null
    private var disposed = false

    @Synchronized
    fun close() {
        disposed = true
        client?.close()
        client = null
    }

    @Synchronized
    private fun session(reset: Boolean): Client {
        check(!disposed)
        if (reset) {
            client?.close()
            client = null
        }
        return client ?: checkNotNull(Avi.newClient()).also { client = it }
    }

    private fun call(request: Command): Reply {
        val body = buildJsonObject {
            put("op", request.op)
            request.fields.forEach { (key, value) -> put(key, value) }
        }
        val response = session(request.op == "connect" || request.op == "pair").execute(body.toString())
        return json.decodeFromString(response)
    }

    suspend fun execute(request: Command): Reply = withContext(Dispatchers.IO) {
        lock.withLock {
            val credentials = when (request.op) {
                "restore" -> saved.value ?: return@withLock Reply()
                "pair" -> {
                    val expected = requireNotNull(pairingOrigin(request.fields.getValue("qr")))
                    val result = call(request)
                    if (result.error != null) return@withLock result
                    require(result.origin == expected && !result.token.isNullOrBlank())
                    Credentials(expected, result.token).also { saved.set(it) }
                }
                "connect" -> Credentials(request.fields.getValue("origin"), request.fields.getValue("token"))
                "forget" -> {
                    synchronized(this@AviBridge) {
                        client?.close()
                        client = null
                    }
                    saved.set(null)
                    return@withLock Reply()
                }
                else -> return@withLock call(request)
            }
            require(validOrigin(credentials.origin) && credentials.token.isNotBlank())
            val result = call(Command("connect", mapOf("origin" to credentials.origin, "token" to credentials.token)))
            if (result.error == null && request.op == "connect") saved.set(credentials)
            result
        }
    }
}
