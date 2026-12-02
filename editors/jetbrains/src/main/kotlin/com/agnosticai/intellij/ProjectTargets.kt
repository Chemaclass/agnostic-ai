package com.agnosticai.intellij

import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.stream.JsonReader
import com.google.gson.stream.JsonToken
import com.intellij.execution.ExecutionException
import com.intellij.execution.configurations.GeneralCommandLine
import com.intellij.execution.process.CapturingProcessHandler
import com.intellij.ide.impl.isTrusted
import com.intellij.ide.trustedProjects.TrustedProjectsListener
import com.intellij.openapi.Disposable
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.project.Project
import com.intellij.openapi.vfs.VirtualFileManager
import com.intellij.openapi.vfs.newvfs.BulkFileListener
import com.intellij.openapi.vfs.newvfs.events.VFileContentChangeEvent
import com.intellij.openapi.vfs.newvfs.events.VFileCopyEvent
import com.intellij.openapi.vfs.newvfs.events.VFileCreateEvent
import com.intellij.openapi.vfs.newvfs.events.VFileDeleteEvent
import com.intellij.openapi.vfs.newvfs.events.VFileEvent
import com.intellij.openapi.vfs.newvfs.events.VFileMoveEvent
import com.intellij.openapi.vfs.newvfs.events.VFilePropertyChangeEvent
import com.intellij.ui.EditorNotifications
import java.io.IOException
import java.io.StringReader
import java.nio.file.InvalidPathException
import java.nio.file.Path

internal data class TargetInputChange(
    val path: Path,
    val directory: Boolean = false,
    val caseSensitive: Boolean = true,
)

internal data class StatusTargetResult(
    val targets: List<String> = emptyList(),
    val retryOnInputChange: Boolean = false,
)

internal class ProjectTargetCache(
    private val load: (Path, String) -> StatusTargetResult,
    private val submit: (() -> Unit) -> Unit,
    private val refreshed: () -> Unit,
) {
    private data class Key(val root: Path, val binary: String)
    private class Entry(var result: StatusTargetResult? = null, var inputsChanged: Boolean = false)
    private val entries = mutableMapOf<Key, Entry>()
    private var closed = false

    @Synchronized
    fun targets(root: Path, binary: String): List<String> {
        if (closed) return emptyList()
        val key = Key(root.toAbsolutePath().normalize(), binary)
        val existing = entries[key]
        if (existing != null) return existing.result?.targets.orEmpty()
        val entry = Entry()
        entries[key] = entry
        submit {
            if (isCurrent(key, entry) && complete(key, entry, load(key.root, key.binary))) refreshed()
        }
        return entry.result?.targets.orEmpty()
    }

    @Synchronized
    fun invalidate(root: Path) {
        val normalized = root.toAbsolutePath().normalize()
        entries.keys.removeIf { it.root == normalized }
    }

    @Synchronized
    fun inputsChanged(root: Path, binary: String, paths: List<TargetInputChange>): Boolean {
        val key = Key(root.toAbsolutePath().normalize(), binary)
        val entry = entries[key] ?: return false
        val result = entry.result
        if (result?.retryOnInputChange == false || paths.none { affectsTargetInputs(key.root, it) }) return false
        if (result == null) {
            entry.inputsChanged = true
            return false
        }
        entries.remove(key)
        return true
    }

    @Synchronized
    fun clear() {
        entries.clear()
    }

    @Synchronized
    fun close() {
        closed = true
        entries.clear()
    }

    @Synchronized
    private fun isCurrent(key: Key, entry: Entry): Boolean = entries[key] === entry

    @Synchronized
    private fun complete(key: Key, entry: Entry, result: StatusTargetResult): Boolean {
        if (entries[key] !== entry) return false
        if (result.retryOnInputChange && entry.inputsChanged) entries.remove(key)
        else entry.result = result
        return true
    }
}

@Service(Service.Level.PROJECT)
internal class ProjectTargets(private val project: Project) : Disposable {
    private val application = ApplicationManager.getApplication()
    @Volatile private var activeRoot: Path? = null
    private val cache = ProjectTargetCache(
        load = { root, binary ->
            if (project.isDisposed || !project.isTrusted()) StatusTargetResult() else loadStatusTargets(root, binary)
        },
        submit = { task -> application.executeOnPooledThread(Runnable(task)) },
        refreshed = ::refreshBanners,
    )

    init {
        val changes = application.messageBus.connect(this)
        changes.subscribe(VirtualFileManager.VFS_CHANGES, object : BulkFileListener {
            override fun after(events: List<VFileEvent>) {
                val base = project.basePath?.let { Path.of(it).toAbsolutePath().normalize() } ?: return
                val paths = events.flatMap(::changedPaths)
                if (paths.isEmpty()) return
                val roots = paths.mapNotNull { targetConfigRoot(base, it) }.toSet()
                roots.forEach(cache::invalidate)
                val root = activeRoot
                val retry = root != null && cache.inputsChanged(root, AgnosticAi.binary(), paths)
                if (roots.isNotEmpty() || retry) refreshBanners()
            }
        })
        changes.subscribe(TrustedProjectsListener.TOPIC, object : TrustedProjectsListener {
            override fun onProjectTrusted(project: Project) {
                if (project === this@ProjectTargets.project) clear()
            }

            override fun onProjectUntrusted(project: Project) {
                if (project === this@ProjectTargets.project) clear()
            }
        })
    }

    fun targets(root: Path): List<String> {
        if (project.isDisposed || !project.isTrusted() || AgnosticAi.configFile(root) == null) return emptyList()
        activeRoot = root
        return cache.targets(root, AgnosticAi.binary())
    }

    fun clear() {
        cache.clear()
        refreshBanners()
    }

    override fun dispose() = cache.close()

    private fun refreshBanners() {
        application.invokeLater {
            if (!project.isDisposed) EditorNotifications.getInstance(project).updateAllNotifications()
        }
    }
}

private fun changedPaths(event: VFileEvent): List<TargetInputChange> {
    val fileSystem = event.fileSystem
    if (fileSystem.protocol != "file") return emptyList()
    val paths = when (event) {
        is VFileMoveEvent -> listOf(event.oldPath, event.newPath)
        is VFilePropertyChangeEvent -> if (event.isRename) listOf(event.oldPath, event.newPath) else emptyList()
        is VFileCopyEvent -> listOf("${event.newParent.path}/${event.newChildName}")
        is VFileContentChangeEvent, is VFileCreateEvent, is VFileDeleteEvent -> listOf(event.path)
        else -> emptyList()
    }
    if (paths.isEmpty()) return emptyList()
    val directory = if (event is VFileCreateEvent) event.isDirectory else event.file?.isDirectory == true
    return paths.mapNotNull { path ->
        normalizedPath(path)?.let { TargetInputChange(it, directory, fileSystem.isCaseSensitive) }
    }
}

internal fun targetConfigRoot(base: Path, change: TargetInputChange): Path? {
    val file = change.path
    val fileName = file.fileName?.toString() ?: return null
    val name = if (change.caseSensitive) fileName else fileName.lowercase()
    if (!AgnosticAi.isConfigFileName(name) && name != AgnosticAi.LOCAL_OVERRIDE_FILE_NAME) return null
    val root = file.parent ?: return null
    return root.takeIf { it == base || it.parent == base }
}

private fun normalizedPath(path: String): Path? = try {
    Path.of(path).toAbsolutePath().normalize()
} catch (_: InvalidPathException) {
    null
}

private val retryNoiseDirectories = setOf(".git", ".hg", ".svn", ".gradle", "build", "dist", "node_modules", "out", "target")
private val sourceExtensions = setOf("md", "yaml", "yml")

// A failed status call has no source paths to narrow recovery to configured directories.
private fun affectsTargetInputs(root: Path, change: TargetInputChange): Boolean {
    val path = change.path
    if (!path.startsWith(root)) return false
    val noisyPath = root.relativize(path).any {
        val name = it.toString()
        (if (change.caseSensitive) name else name.lowercase()) in retryNoiseDirectories
    }
    if (noisyPath) return false
    if (change.directory) return true
    val extension = path.fileName?.toString()?.substringAfterLast('.', "") ?: return false
    return extension in sourceExtensions
}

private fun loadStatusTargets(root: Path, binary: String): StatusTargetResult {
    val command = GeneralCommandLine(listOf(binary, "status", "--json"))
        .withWorkDirectory(root.toFile())
        .withCharset(Charsets.UTF_8)
        .withParentEnvironmentType(GeneralCommandLine.ParentEnvironmentType.SYSTEM)
    val output = try {
        CapturingProcessHandler(command).runProcess(15_000, true)
    } catch (_: ExecutionException) {
        return StatusTargetResult()
    }
    if (output.isTimeout || output.isCancelled) return StatusTargetResult(retryOnInputChange = true)
    return statusTargets(output.exitCode, output.stdout)
}

internal fun statusTargets(exitCode: Int, stdout: String): StatusTargetResult {
    if (exitCode != 0) return StatusTargetResult(retryOnInputChange = true)
    val document = try {
        JsonReader(StringReader(stdout)).use { reader ->
            val result = statusJSON.read(reader)
            if (reader.peek() != JsonToken.END_DOCUMENT) return StatusTargetResult()
            result
        }
    } catch (_: IOException) {
        return StatusTargetResult()
    }
    if (!document.isJsonObject) return StatusTargetResult()
    val targets = document.asJsonObject.get("targets") ?: return StatusTargetResult()
    if (!targets.isJsonArray || targets.asJsonArray.any { !it.isJsonPrimitive || !it.asJsonPrimitive.isString }) {
        return StatusTargetResult()
    }
    return StatusTargetResult(targets.asJsonArray.map { it.asString })
}

private val statusJSON = Gson().getAdapter(JsonElement::class.java)
