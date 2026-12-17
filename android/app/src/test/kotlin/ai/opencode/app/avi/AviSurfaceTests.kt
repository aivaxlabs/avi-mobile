package ai.opencode.app.avi

import ai.opencode.core.ui.OpenCodeAppTheme
import android.app.Application
import android.graphics.Bitmap
import androidx.compose.material3.Surface
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.v2.createComposeRule
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = Application::class, qualifiers = "en-rUS-w480dp-h900dp-mdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class AviSurfaceTests {
    @get:Rule val ui = createComposeRule()
    private val commands = mutableListOf<Command>()
    private val catalog = Catalog(
        models = listOf(
            AviModel("a", "North / Swift", emptyList(), false),
            AviModel("b", "West / Deep", listOf("low", "high"), true),
        ),
        levels = listOf(Level("Fast", "a", ""), Level("Expert", "b", "high")),
        model = "a",
    )
    private val chat = Chat(
        id = "main",
        title = "Release notes",
        parent = "",
        sides = listOf(ThreadItem("child", "Review")),
        methods = listOf("chat:send", "goals:start", "side-chats:create"),
        messages = listOf(Message("one", "user", "Summarize the release.")),
        running = false,
        model = "a",
        effort = "",
        mode = "chat",
        permission = "read_only",
    )
    private val conversation = AviState(
        page = Page.Conversation,
        catalog = catalog,
        chat = chat,
        draft = Draft(text = "Check changes", model = "a", permission = "read_only"),
    )

    private fun render(initial: AviState) {
        val state = mutableStateOf(initial)
        val feature = AviFeature({ error("No bridge in UI tests") }, { error("No notifications") })
        ui.setContent {
            OpenCodeAppTheme {
                Surface {
                    Workspace(state.value, { action ->
                        if (action is Action.Run) commands.add(action.command)
                        else state.value = feature.reduce(state.value, action).state
                    }, {})
                }
            }
        }
    }

    private fun capture(name: String) {
        val bitmap = ui.onRoot().captureToImage().asAndroidBitmap()
        val folder = File("build/reports/avi").apply { mkdirs() }
        folder.resolve("$name.png").outputStream().use {
            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
        }
    }

    @Test fun sidebarSeparatesBotsAndProjectsAndOpensTheSelectedThread() {
        render(AviState(
            catalog = catalog,
            methods = listOf("server:info", "conversations:create"),
            groups = listOf(
                Group("Bots", "", true, listOf(ThreadItem("bot", "Daily digest"))),
                Group("Website", "/site", false, listOf(ThreadItem("main", chat.title))),
            ),
        ))
        ui.onNodeWithText("Bots").assertIsDisplayed()
        ui.onNodeWithText("Website").assertIsDisplayed()
        ui.onAllNodesWithText("New Chat").assertCountEquals(2)
        ui.onNodeWithText("Enable Notifications").assertDoesNotExist()
        capture("sidebar")
        ui.onNodeWithText("Server").performClick()
        ui.onNodeWithText(chat.title).performClick()
        ui.runOnIdle {
            assertEquals(listOf("server", "open"), commands.map { it.op })
            assertEquals("main", commands.last().fields["id"])
        }
    }

    @Test fun serverShowsTheActiveProfileGlobalMcpAndSkillScope() {
        val server = ServerInfo(
            activeProfileId = "work",
            profiles = listOf(Profile("work", "Studio", true)),
            mcpServers = listOf(Mcp("Files", "connected", true, 4)),
            skills = listOf(Skill("Review", "project", true)),
        )
        render(AviState(page = Page.Server, catalog = catalog, server = server, methods = listOf("server:info")))
        ui.onNodeWithText("Studio · Running · Active profile").assertIsDisplayed()
        ui.onNodeWithText("Files · connected · Tools: 4").assertIsDisplayed()
        ui.onNodeWithText("Review · project", substring = true).assertIsDisplayed()
        capture("server")
    }

    @Test fun levelAndAdvancedEffortAreAppliedToTheNextMessage() {
        render(conversation)
        ui.onNodeWithText("North / Swift").performScrollTo().performClick()
        ui.onNodeWithContentDescription("Fast").performSemanticsAction(SemanticsActions.SetProgress) { it(1f) }
        ui.onNodeWithText("Expert").assertIsDisplayed()
        ui.onNodeWithText("Advanced").performClick()
        ui.onNodeWithText("Choose Model").assertIsDisplayed()
        ui.onNodeWithText("Reasoning effort: high").performClick()
        ui.onNodeWithText("low").performClick()
        ui.onNodeWithText("Done").performClick()
        ui.onNodeWithText("Record Audio").assertIsDisplayed()
        ui.onNodeWithText("Send").performClick()
        ui.runOnIdle {
            assertEquals("b", commands.single().fields["model"])
            assertEquals("low", commands.single().fields["effort"])
        }
    }

    @Test fun permissionAndPursuitAreAppliedAtSendTime() {
        render(conversation)
        ui.onNodeWithText("Summarize the release.").assertIsDisplayed()
        ui.onNodeWithText("+ Permissions: Read Only").performClick()
        ui.onNodeWithText("Ask for Approval").performClick()
        ui.onNodeWithText("Chat").performClick()
        ui.onNodeWithText("Pursuit").performClick()
        capture("chat")
        ui.onNodeWithText("Send").performClick()
        ui.runOnIdle {
            assertEquals("ask_for_approval", commands.single().fields["permission"])
            assertEquals("pursuit", commands.single().fields["mode"])
        }
    }

    @Test fun sideActionsCreateAndOpenWithoutDeleting() {
        render(conversation)
        ui.onNodeWithText("New Side Chat").performClick()
        ui.onNodeWithText("Review").performClick()
        ui.runOnIdle {
            assertEquals(listOf("side", "open"), commands.map { it.op })
            assertEquals(listOf("main", "child"), commands.map { it.fields["id"] })
        }
    }

    @Test fun returnToParentOnlyOpensTheParent() {
        render(conversation.copy(chat = chat.copy(id = "child", parent = "main", sides = emptyList())))
        ui.onNodeWithText("New Side Chat").assertDoesNotExist()
        ui.onNodeWithText("Parent Chat").performClick()
        ui.runOnIdle {
            assertEquals("open", commands.single().op)
            assertEquals("main", commands.single().fields["id"])
        }
    }
}
