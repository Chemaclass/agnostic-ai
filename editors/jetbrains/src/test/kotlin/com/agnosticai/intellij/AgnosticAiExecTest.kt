package com.agnosticai.intellij

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeFalse
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.nio.file.Files
import java.nio.file.Path

class AgnosticAiExecTest {
    @Rule @JvmField val folder = TemporaryFolder()

    private fun script(body: String): Path {
        assumeFalse(System.getProperty("os.name").lowercase().contains("win"))
        val file = folder.newFile("fake-cli").toPath()
        Files.writeString(file, "#!/bin/sh\n$body\n")
        file.toFile().setExecutable(true)
        return file
    }

    private fun printBytes(stdout: Int, stderr: Int, exit: Int = 0) = script(
        "head -c $stdout /dev/zero | tr '\\0' 'o'\nhead -c $stderr /dev/zero | tr '\\0' 'e' >&2\nexit $exit",
    )

    @Test fun returnsOutputLargerThanThePipeOnBothStreams() {
        val cli = printBytes(200_000, 100_000, 3)
        val result = AgnosticAi.exec(cli.toString(), emptyList(), folder.root.toPath(), 20)
        assertEquals(3, result.exitCode)
        assertEquals("o".repeat(200_000), result.stdout)
        assertEquals("e".repeat(100_000), result.stderr)
        assertTrue(result.binaryFound)
    }

    @Test fun returnsOutputLargerThanOneMebibyte() {
        val cli = printBytes(3 * 1024 * 1024, 2 * 1024 * 1024)
        val result = AgnosticAi.exec(cli.toString(), emptyList(), folder.root.toPath(), 30)
        assertEquals(0, result.exitCode)
        assertEquals(3 * 1024 * 1024, result.stdout.length)
        assertEquals(2 * 1024 * 1024, result.stderr.length)
    }

    @Test fun reportsTimeoutForACommandThatRunsTooLong() {
        val cli = script("sleep 30")
        val result = AgnosticAi.exec(cli.toString(), emptyList(), folder.root.toPath(), 1)
        assertEquals(-2, result.exitCode)
        assertEquals("agnostic-ai timed out after 1s", result.stderr)
        assertTrue(result.binaryFound)
    }

    @Test fun reportsMissingBinary() {
        val result = AgnosticAi.exec(folder.root.toPath().resolve("absent").toString(), emptyList(), folder.root.toPath(), 5)
        assertFalse(result.binaryFound)
    }

    @Test fun runsInTheGivenWorkingDirectory() {
        val cli = script("pwd")
        val result = AgnosticAi.exec(cli.toString(), emptyList(), folder.root.toPath(), 5)
        assertEquals(folder.root.toPath().toRealPath(), Path.of(result.stdout.trim()).toRealPath())
    }
}
