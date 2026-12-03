package com.agnosticai.intellij.statusbar

import com.agnosticai.intellij.AgnosticAi.ExecResult
import org.junit.Assert.assertEquals
import org.junit.Test

class DriftStatusBarFactoryTest {
    @Test fun untrustedProjectRunsNoCheck() {
        var calls = 0

        val status = driftRefresh(trusted = false) {
            calls++
            checkResult(exitCode = 0)
        }

        assertEquals(0, calls)
        assertEquals("agnostic-ai: not trusted" to "Trust this project to check drift", status)
    }

    @Test fun trustedProjectRunsTheCheck() {
        assertEquals(
            "agnostic-ai: in sync" to "All target files are up to date",
            driftRefresh(trusted = true) { checkResult(exitCode = 0) },
        )
    }

    @Test fun errorsWithoutWritesShowCheckFailure() {
        val errors = """[{"target":"agnostic-ai","message":"rules/testing.md: unknown field alwaysApplies; use alwaysApply"}]"""

        assertEquals(
            "agnostic-ai: check failed" to "agnostic-ai: rules/testing.md: unknown field alwaysApplies; use alwaysApply",
            driftStatus(checkResult(exitCode = 1, errors = errors)),
        )
    }

    @Test fun showsAllErrorsEvenWhenTheCheckReturnsSuccessAndWrites() {
        val errors = """
            [{"target":"claude","message":"fix the \"rules\" file"},
             {"target":"codex","message":"missing include\nSee AGENTS.md"}]
        """.trimIndent()
        val writes = """[{"target":"claude","path":"CLAUDE.md","action":"missing","bytes":120}]"""

        assertEquals(
            "agnostic-ai: check failed" to "claude: fix the \"rules\" file\ncodex: missing include\nSee AGENTS.md",
            driftStatus(checkResult(exitCode = 0, writes = writes, errors = errors)),
        )
    }

    @Test fun reportsDriftWhenTheCheckFindsChanges() {
        val writes = """[{"target":"claude","path":"CLAUDE.md","action":"missing","bytes":120}]"""

        assertEquals(
            "agnostic-ai: 1 drifted" to "Run Tools ▸ agnostic-ai ▸ Sync to reconcile",
            driftStatus(checkResult(exitCode = 1, writes = writes)),
        )
    }

    @Test fun reportsCleanWhenTheCheckFindsNoChanges() {
        assertEquals(
            "agnostic-ai: in sync" to "All target files are up to date",
            driftStatus(checkResult(exitCode = 0)),
        )
    }

    @Test fun preservesTheStatusWhenTheCheckReturnsNoJson() {
        val result = ExecResult(exitCode = 1, stdout = "no JSON", stderr = "read config: permission denied", binaryFound = true)
        assertEquals("agnostic-ai: drift" to "read config: permission denied", driftStatus(result))
    }

    @Test fun emptyWritesArrayCountsZero() {
        val json = """{"version":"1","command":"sync --check","writes":[],"skipped":[],"errors":[]}"""
        assertEquals(0, parseWritesCount(json))
    }

    @Test fun singleWriteCountsOne() {
        val json = """
            {"version":"1","command":"sync --check",
             "writes":[{"target":"claude","path":"CLAUDE.md","action":"missing","bytes":120}],
             "skipped":[],"errors":[]}
        """.trimIndent()
        assertEquals(1, parseWritesCount(json))
    }

    @Test fun threeWritesCountsThree() {
        val json = """
            {"writes":[
              {"target":"claude","path":"CLAUDE.md","action":"missing","bytes":1},
              {"target":"codex","path":"AGENTS.md","action":"stale","bytes":2},
              {"target":"cursor","path":".cursor/rules/x.mdc","action":"missing","bytes":3}
            ]}
        """.trimIndent()
        assertEquals(3, parseWritesCount(json))
    }

    @Test fun missingWritesKeyReturnsNegativeOne() {
        val json = """{"version":"1","command":"sync"}"""
        assertEquals(-1, parseWritesCount(json))
    }

    @Test fun ignoresWritesValueInOtherKey() {
        // "writes" appearing as a value inside another object should not
        // confuse the matcher. Practically this never happens in the
        // schema, but the parser shouldn't be brittle either.
        val json = """{"comment":"writes count","writes":[{"a":1}]}"""
        assertEquals(1, parseWritesCount(json))
    }

    private fun checkResult(exitCode: Int, writes: String = "[]", errors: String = "[]") = ExecResult(
        exitCode = exitCode,
        stdout = """{"version":"1","command":"sync --check","writes":$writes,"skipped":[],"errors":$errors}""",
        stderr = "",
        binaryFound = true,
    )
}
