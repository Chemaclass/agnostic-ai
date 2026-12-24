// The agnostic-ai version that serves the page, for the sidebar badge.

/** Each published release has its notes on its GitHub release page. */
const RELEASE_NOTES_URL = 'https://github.com/Chemaclass/agnostic-ai/releases/tag/'

/** A published release as `--version` prints it, such as 0.91.0 or 0.92.0-rc.1. */
const RELEASE_VERSION = /^v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)$/

/** `devBuild` names a build past that release, which still prints its version: dev-4804ee2, or dev with no commit known. */
export function servingRelease(version: string, devBuild?: string): { kind: 'release'; label: string; notesUrl: string } | { kind: 'build'; label: string; title: string } {
  const release = RELEASE_VERSION.exec(version)
  if (!release) return { kind: 'build', label: version, title: `${version} development build` }
  const tag = `v${release[1]}`
  if (devBuild) {
    const named = devBuild === 'dev' ? '' : ` ${devBuild}`
    return { kind: 'build', label: `${tag} dev`, title: `${tag} development build${named}, not a published release` }
  }
  return { kind: 'release', label: tag, notesUrl: RELEASE_NOTES_URL + tag }
}

export interface RequiredRelease {
  label: string
  state: 'met' | 'unmet' | 'unchecked'
  title: string
}

/** The config's `requires` beside the serving version, and whether that version meets it. */
export function requiredRelease(served: { userLevel: boolean; version?: string; devBuild?: string; requires?: string; requiresMet?: boolean | null }): RequiredRelease | undefined {
  if (!served.requires) return undefined
  const needs = `${served.userLevel ? 'The user setup' : 'This project'} needs agnostic-ai ${served.requires}`
  const running = served.version ? servingRelease(served.version, served.devBuild).label : 'the running build'
  const label = `requires ${served.requires}`
  if (served.requiresMet === true) return { label, state: 'met', title: `${needs}; ${running} meets it.` }
  if (served.requiresMet === false) return { label, state: 'unmet', title: `${needs}, and ${running} is outside it. Run ${served.userLevel ? 'agnostic-ai sync --scope user' : 'agnostic-ai sync'} to see the fix.` }
  return { label, state: 'unchecked', title: `${needs}. This build is not a release, so it is not checked.` }
}
