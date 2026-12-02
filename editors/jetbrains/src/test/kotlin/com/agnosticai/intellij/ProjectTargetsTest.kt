package com.agnosticai.intellij

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.nio.file.Path

class ProjectTargetsTest {
    @Rule @JvmField val folder = TemporaryFolder()

    @Test fun oneBackgroundRequestPerRootUntilConfigChanges() {
        val root = folder.root.toPath()
        val queued = ArrayDeque<() -> Unit>()
        val calls = mutableListOf<Pair<Path, String>>()
        var refreshes = 0
        var next = listOf("claude", "codex")
        val cache = ProjectTargetCache(
            load = { path, binary ->
                calls += path to binary
                StatusTargetResult(next)
            },
            submit = { queued.addLast(it) },
            refreshed = { refreshes++ },
        )

        assertTrue(cache.targets(root, "first-cli").isEmpty())
        assertTrue(cache.targets(root.resolve("."), "first-cli").isEmpty())
        assertTrue(calls.isEmpty())
        assertEquals(1, queued.size)
        queued.removeFirst()()
        assertEquals(next, cache.targets(root, "first-cli"))
        assertEquals(listOf(root to "first-cli"), calls)
        assertEquals(1, refreshes)

        next = listOf("cursor")
        cache.invalidate(root)
        assertTrue(cache.targets(root, "first-cli").isEmpty())
        queued.removeFirst()()
        assertEquals(next, cache.targets(root, "first-cli"))
        assertEquals(2, calls.size)
        assertEquals(2, refreshes)
    }

    @Test fun discardsAnOutdatedInFlightResult() {
        val root = folder.root.toPath()
        val queued = ArrayDeque<() -> Unit>()
        var next = listOf("cursor")
        var refreshes = 0
        val cache = ProjectTargetCache(
            load = { _, _ -> StatusTargetResult(next) },
            submit = { queued.addLast(it) },
            refreshed = { refreshes++ },
        )

        cache.targets(root, "cli")
        cache.invalidate(root)
        cache.targets(root, "cli")
        queued.removeLast()()
        next = listOf("stale")
        queued.removeFirst()()

        assertEquals(listOf("cursor"), cache.targets(root, "cli"))
        assertEquals(1, refreshes)
    }

    @Test fun cachesMissingBinaryAndReloadsWhenBinaryChanges() {
        val root = folder.root.toPath()
        val queued = ArrayDeque<() -> Unit>()
        val cache = ProjectTargetCache(
            load = { _, binary ->
                if (binary == "missing-cli") StatusTargetResult()
                else statusTargets(0, """{"targets":["claude"]}""")
            },
            submit = { queued.addLast(it) },
            refreshed = {},
        )

        assertTrue(cache.targets(root, "missing-cli").isEmpty())
        queued.removeFirst()()
        val source = listOf(TargetInputChange(root.resolve(".agnostic-ai/rules/rule.md")))
        assertFalse(cache.inputsChanged(root, "missing-cli", source))
        assertTrue(cache.targets(root, "missing-cli").isEmpty())
        assertTrue(queued.isEmpty())
        assertTrue(cache.targets(root, "installed-cli").isEmpty())
        queued.removeFirst()()
        assertFalse(cache.inputsChanged(root, "installed-cli", source))
        assertEquals(listOf("claude"), cache.targets(root, "installed-cli"))
        assertTrue(queued.isEmpty())
    }

    @Test fun reloadsAfterAStatusFailureWhenProjectInputsChange() {
        val root = folder.root.toPath()
        val recoveries = listOf(
            listOf(TargetInputChange(root.resolve(".agnostic-ai/settings/bad.yaml"))),
            listOf(
                TargetInputChange(root.resolve(".agnostic-ai/local/environments/bad.yaml")),
                TargetInputChange(root.resolve(".agnostic-ai/local/environments/bad.disabled")),
            ),
            listOf(
                TargetInputChange(root.resolve("../broken.md").normalize()),
                TargetInputChange(root.resolve("custom/source/review.md")),
            ),
            listOf(TargetInputChange(root.resolve("policy/settings.yml"))),
            listOf(TargetInputChange(root.resolve("custom/source"), directory = true)),
        )
        for (changes in recoveries) {
            val queued = ArrayDeque<() -> Unit>()
            var next = statusTargets(1, "")
            val cache = ProjectTargetCache(
                load = { _, _ -> next },
                submit = { queued.addLast(it) },
                refreshed = {},
            )

            cache.targets(root, "cli")
            queued.removeFirst()()
            assertTrue(cache.targets(root, "cli").isEmpty())
            val noise = listOf(
                TargetInputChange(root.resolve("../neighbour/settings/fixed.yaml").normalize()),
                TargetInputChange(root.resolve("source.kt")),
                TargetInputChange(root.resolve("module/build/generated"), directory = true),
                TargetInputChange(root.resolve("node_modules/example/README.md")),
                TargetInputChange(root.resolve(".git/objects"), directory = true),
            )
            assertFalse(cache.inputsChanged(root, "cli", noise))
            assertFalse(cache.inputsChanged(root, "different-cli", changes))
            assertTrue(queued.isEmpty())
            assertTrue(cache.inputsChanged(root, "cli", changes))

            next = statusTargets(0, """{"targets":["codex"]}""")
            assertTrue(cache.targets(root, "cli").isEmpty())
            queued.removeFirst()()
            assertEquals(listOf("codex"), cache.targets(root, "cli"))
            assertFalse(cache.inputsChanged(root, "cli", changes))
            assertTrue(queued.isEmpty())
        }
    }

    @Test fun retriesAFailedRequestThatOverlappedAPathChange() {
        val root = folder.root.toPath()
        val queued = ArrayDeque<() -> Unit>()
        var refreshes = 0
        var next = statusTargets(1, "")
        val cache = ProjectTargetCache(
            load = { _, _ -> next },
            submit = { queued.addLast(it) },
            refreshed = { refreshes++ },
        )

        cache.targets(root, "cli")
        val moved = listOf(TargetInputChange(root.resolve(".agnostic-ai/local"), directory = true))
        assertFalse(cache.inputsChanged(root, "cli", moved))
        queued.removeFirst()()
        assertEquals(1, refreshes)

        next = statusTargets(0, """{"targets":[]}""")
        cache.targets(root, "cli")
        queued.removeFirst()()
        assertFalse(cache.inputsChanged(root, "cli", moved))
        assertTrue(cache.targets(root, "cli").isEmpty())
        assertTrue(queued.isEmpty())
    }

    @Test fun decodesStatusWithoutGuessingTargetsOnFailure() {
        val status = """{"project":"test","targets":["codex","cursor"]}"""
        assertEquals(StatusTargetResult(listOf("codex", "cursor")), statusTargets(0, status))
        assertEquals(StatusTargetResult(retryOnInputChange = true), statusTargets(1, status))
        for (invalid in listOf("", "not JSON", """{"project":"test"}""", """{"targets":[cursor]}""", """{"targets":["cursor",2]}""")) {
            assertEquals(StatusTargetResult(), statusTargets(0, invalid))
        }
        assertEquals(StatusTargetResult(), statusTargets(0, """{"targets":null}"""))
        assertEquals(StatusTargetResult(), statusTargets(0, """{"targets":[]}"""))
    }

    @Test fun tracksConfigFilesOnlyAtProjectRootCandidates() {
        val base = folder.root.toPath()
        val module = base.resolve("module")
        for (name in listOf("agnostic-ai.yaml", "agnostic.config.yaml", "agnostic-ai.local.yaml")) {
            assertEquals(base, targetConfigRoot(base, TargetInputChange(base.resolve(name))))
            assertEquals(module, targetConfigRoot(base, TargetInputChange(module.resolve(name))))
            assertNull(targetConfigRoot(base, TargetInputChange(module.resolve("nested").resolve(name))))
        }
        assertNull(targetConfigRoot(base, TargetInputChange(base.resolve("rules/a.md"))))
        val upper = base.resolve("AGNOSTIC-AI.LOCAL.YAML")
        assertNull(targetConfigRoot(base, TargetInputChange(upper)))
        assertEquals(base, targetConfigRoot(base, TargetInputChange(upper, caseSensitive = false)))
    }
}
