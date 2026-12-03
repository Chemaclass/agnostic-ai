// Process and project-root helpers shared by every entry point.
//
// All actions, the line marker, and the status bar widget shell out to
// the user's installed `agnostic-ai` binary; nothing in this plugin
// bundles the binary or reimplements its logic. Centralizing the
// helpers keeps each surface tiny and consistent.

package com.agnosticai.intellij

import com.agnosticai.intellij.settings.AgnosticAiSettings
import com.intellij.execution.ExecutionException
import com.intellij.execution.configurations.GeneralCommandLine
import com.intellij.execution.process.CapturingProcessHandler
import com.intellij.openapi.project.Project
import com.intellij.openapi.vfs.VirtualFile
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.TimeUnit

object AgnosticAi {
    /** Resolves the binary path from settings, defaulting to `agnostic-ai` on PATH. */
    fun binary(): String {
        val configured = AgnosticAiSettings.instance.state.binaryPath.trim()
        return if (configured.isEmpty()) "agnostic-ai" else configured
    }

    /** Config file names in lookup order: the CLI prefers agnostic-ai.yaml. */
    val CONFIG_FILE_NAMES = listOf("agnostic-ai.yaml", "agnostic.config.yaml")

    /** The per-developer file the CLI merges over the base config. */
    const val LOCAL_OVERRIDE_FILE_NAME = "agnostic-ai.local.yaml"

    /** Whether a file name is one of the config file names. */
    fun isConfigFileName(name: String): Boolean = name in CONFIG_FILE_NAMES

    /** The config file in dir, preferring agnostic-ai.yaml like the CLI. */
    fun configFile(dir: Path): Path? = CONFIG_FILE_NAMES.map { dir.resolve(it) }.firstOrNull { Files.exists(it) }

    /**
     * Returns the first workspace folder that contains a config file,
     * or the project base path as a fallback so a clean tree can still
     * launch the binary (which surfaces its own error).
     */
    fun projectRoot(project: Project): Path? = project.basePath?.let { projectRoot(Path.of(it)) }

    /** The folder under basePath that holds the config, children sorted by name. */
    fun projectRoot(basePath: Path): Path {
        if (configFile(basePath) != null) return basePath
        // Walk one level deep for a Gradle/Maven multi-module setup.
        val children = runCatching { Files.list(basePath).use { it.sorted().toList() } }.getOrNull() ?: emptyList()
        for (child in children) {
            if (configFile(child) != null) return child
        }
        return basePath
    }

    /** Quick check used by the line marker to suppress non-spec files. */
    fun isInsideSpecSources(root: Path, file: VirtualFile): Boolean {
        val filePath = runCatching { Path.of(file.path) }.getOrNull() ?: return false
        val rel = runCatching { root.relativize(filePath) }.getOrNull() ?: return false
        val segs = rel.toString().replace('\\', '/').split('/')
        if (segs.size < 2) return false
        val kinds = setOf("agents", "skills", "rules", "hooks", "mcps")
        if (kinds.contains(segs[0])) return true
        if (segs.size >= 3 && segs[0].startsWith(".") && kinds.contains(segs[1])) return true
        return false
    }

    data class ExecResult(val exitCode: Int, val stdout: String, val stderr: String, val binaryFound: Boolean)

    /**
     * Runs the binary synchronously. Caller decides how to surface the
     * result; we never raise, only report. binaryFound=false means the
     * configured binary was not on PATH and the caller should pop the
     * "install agnostic-ai" hint.
     */
    fun exec(args: List<String>, cwd: Path, timeoutSeconds: Long = 30): ExecResult =
        exec(binary(), args, cwd, timeoutSeconds)

    internal fun exec(binary: String, args: List<String>, cwd: Path, timeoutSeconds: Long): ExecResult {
        val command = GeneralCommandLine(listOf(binary) + args)
            .withWorkDirectory(cwd.toFile())
            .withCharset(Charsets.UTF_8)
            .withParentEnvironmentType(GeneralCommandLine.ParentEnvironmentType.SYSTEM)
        val output = try {
            CapturingProcessHandler(command).runProcess(TimeUnit.SECONDS.toMillis(timeoutSeconds).toInt(), true)
        } catch (_: ExecutionException) {
            return ExecResult(-1, "", "agnostic-ai not found on PATH", false)
        }
        if (output.isTimeout) {
            return ExecResult(-2, "", "agnostic-ai timed out after ${timeoutSeconds}s", true)
        }
        return ExecResult(output.exitCode, output.stdout, output.stderr, true)
    }
}
