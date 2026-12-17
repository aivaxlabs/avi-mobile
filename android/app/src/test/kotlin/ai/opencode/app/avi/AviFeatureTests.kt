package ai.opencode.app.avi

import java.nio.ByteBuffer
import java.nio.ByteOrder
import org.junit.Assert.*
import org.junit.Test

class AviFeatureTests {
    private val chat = Chat("thread", "Title", "", emptyList(), listOf("chat:send"), emptyList(), false, "m", "high", "plan", "read_only")
    private val model = AviModel("m", "Provider / Model", listOf("high"), true)
    private val notices = mutableListOf<Notice>()
    private val feature = AviFeature({ error("No live calls") }, notices::add)

    @Test fun pairingRejectsUntrustedOriginAndOtherProtocols() {
        val qr = """{"type":"avi-app","version":1,"origin":"https://example.invalid","code":"${"x".repeat(32)}"}"""
        assertEquals("https://example.invalid", pairingOrigin(qr))
        assertNull(pairingOrigin(qr.replace("avi-app", "opencode")))
        assertNull(pairingOrigin(qr.replace("https", "http")))
        assertNull(pairingOrigin(qr.replace("example.invalid", "host@example.invalid")))
        assertNull(pairingOrigin(qr.replace("example.invalid", "example.invalid/path")))
        assertNull(pairingOrigin(qr.replace("xx", "x")))
    }

    @Test fun wavPreservesSamplesAndRejectsPartialAndOversizedFrames() {
        val samples = byteArrayOf(-1, 0, 0, 1)
        val data = wav(samples)
        val header = ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN)
        assertEquals("RIFF", data.decodeToString(0, 4))
        assertEquals(40, header.getInt(4))
        assertEquals(1, header.getShort(22).toInt())
        assertEquals(16000, header.getInt(24))
        assertEquals(16, header.getShort(34).toInt())
        assertEquals(4, header.getInt(40))
        assertArrayEquals(samples, data.copyOfRange(44, 48))
        assertTrue(runCatching { wav(ByteArray(1)) }.isFailure)
        assertTrue(runCatching { wav(ByteArray(5 * 1024 * 1024)) }.isFailure)
    }

    @Test fun submissionChecksMethodsAudioAndGoalText() {
        val draft = Draft(model = "m", audio = "YWJj")
        assertTrue(draft.canSend(chat, model))
        assertFalse(draft.canSend(chat, model.copy(audio = false)))
        assertFalse(draft.canSend(chat.copy(methods = emptyList()), model))
        val pursuit = draft.copy(mode = "pursuit", permission = "read_only")
        val goalChat = chat.copy(methods = chat.methods + "goals:start")
        assertFalse(pursuit.canSend(goalChat, model))
        assertFalse(pursuit.copy(text = "goal").canSend(chat, model))
        assertTrue(pursuit.copy(text = "goal").canSend(goalChat, model))
        assertEquals("read_only", pursuit.send(chat.id).fields["permission"])
    }

    @Test fun tickPreservesEditsAndNotifiesOnlyAfterOptIn() {
        val opened = feature.reduce(AviState(), Action.Finished("open", Reply(chat = chat))).state
        assertEquals("high", opened.draft.effort)
        val draft = opened.draft.copy(text = "draft", mode = "chat")
        val edited = feature.reduce(opened, Action.Edit(draft)).state
        val tick = Action.Finished("tick", Reply(chat = chat.copy(running = true), notifications = listOf(Notice("n", "Title", "input"))))
        val synced = feature.reduce(edited, tick).state
        assertEquals(draft, synced.draft)
        assertEquals(true, synced.chat?.running)
        assertTrue(notices.isEmpty())
        feature.reduce(synced.copy(alerts = true), tick)
        assertTrue(notices.isEmpty())
        feature.reduce(synced.copy(alerts = true, methods = listOf("sidebar:status")), tick)
        assertEquals("n", notices.single().id)
    }

    @Test fun switchingToASideChatDoesNotLeakOrLoseTheParentDraft() {
        val draft = Draft(text = "pending", audio = "YWJj")
        val parent = AviState(chat = chat, draft = draft)
        val side = chat.copy(id = "side", parent = chat.id)
        val opened = feature.reduce(parent, Action.Finished("side", Reply(chat = side))).state
        assertEquals("", opened.draft.text)
        assertEquals("", opened.draft.audio)
        val returned = feature.reduce(opened, Action.Finished("open", Reply(chat = chat))).state
        assertEquals(draft, returned.draft)
    }

    @Test fun transientErrorKeepsPollingAndRestoresCapabilitiesWithoutResettingTheComposer() {
        val initial = AviState(chat = chat, alerts = true, catalog = Catalog(listOf(model), emptyList(), model.id),
            draft = Draft(text = "unfinished", mode = "ultra"))
        val disconnect = feature.reduce(initial, Action.Finished("tick", Reply(error = "offline"))).state
        val retry = feature.reduce(disconnect, Action.Run(Command("tick"))).state
        assertTrue(retry.polling)
        val reply = Reply(methods = listOf("sidebar:status"), chat = chat.copy(running = true))
        val recovered = feature.reduce(retry, Action.Finished("tick", reply)).state
        assertFalse(recovered.disconnected)
        assertNull(recovered.error)
        assertTrue(recovered.alerts)
        assertEquals(initial.draft, recovered.draft)
        assertEquals(reply.methods, recovered.methods)
    }

    @Test fun revocationClearsServerAndCancelsQueuedServerRequest() {
        val state = AviState(
            page = Page.Server,
            methods = listOf("server:info"),
            server = ServerInfo("private", emptyList(), emptyList(), emptyList()),
            polling = true,
        )
        val queued = feature.reduce(state, Action.Run(Command("server"))).state
        val revoked = feature.reduce(queued, Action.Finished("tick", Reply(methods = emptyList()))).state
        assertEquals(Page.Chats, revoked.page)
        assertNull(revoked.server)
        assertFalse(revoked.busy)
    }

    @Test fun openingDuringPollWaitsAndRejectsStaleChat() {
        val initial = AviState(polling = true, chat = chat)
        val queued = feature.reduce(initial, Action.Run(Command("open", mapOf("id" to "new")))).state
        assertEquals("open", queued.queued?.op)
        val ready = feature.reduce(queued, Action.Finished("tick", Reply(chat = chat))).state
        assertTrue(ready.busy)
        assertNull(ready.queued)
        val opened = feature.reduce(ready, Action.Finished("open", Reply(chat = chat.copy(id = "new")))).state
        val stale = feature.reduce(opened, Action.Finished("tick", Reply(chat = chat))).state
        assertEquals("new", stale.chat?.id)
    }

    @Test fun failedSendRetainsAudioUntilAnAcknowledgment() {
        val draft = Draft(text = "message", audio = "YWJj")
        val initial = AviState(busy = true, draft = draft)
        val failed = feature.reduce(initial, Action.Finished("send", Reply(error = "disconnected"))).state
        assertEquals(draft, failed.draft)
        assertFalse(failed.busy)
        val sent = feature.reduce(initial, Action.Finished("send", Reply())).state
        assertEquals("", sent.draft.audio)
        assertEquals("", sent.draft.text)
    }
}
