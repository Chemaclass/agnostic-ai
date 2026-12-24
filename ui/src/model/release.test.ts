import { describe, expect, it } from 'vitest'
import { requiredRelease, servingRelease } from './release'

describe('serving release', () => {
  it('names a published release and links its notes', () => {
    expect(servingRelease('0.91.0')).toEqual({ kind: 'release', label: 'v0.91.0', notesUrl: 'https://github.com/Chemaclass/agnostic-ai/releases/tag/v0.91.0' })
    expect(servingRelease('v0.92.0-rc.1')).toEqual({ kind: 'release', label: 'v0.92.0-rc.1', notesUrl: 'https://github.com/Chemaclass/agnostic-ai/releases/tag/v0.92.0-rc.1' })
  })

  it('marks a build past a release as dev, with no release to link', () => {
    expect(servingRelease('0.106.0', 'dev-4804ee2')).toEqual({ kind: 'build', label: 'v0.106.0 dev', title: 'v0.106.0 development build dev-4804ee2, not a published release' })
    expect(servingRelease('0.106.0', 'dev')).toMatchObject({ label: 'v0.106.0 dev', title: 'v0.106.0 development build, not a published release' })
    expect(servingRelease('(devel)')).toEqual({ kind: 'build', label: '(devel)', title: '(devel) development build' })
  })
})

describe('required release', () => {
  it('stays away when the config sets no requires', () => {
    expect(requiredRelease({ userLevel: false, version: '0.80.0' })).toBeUndefined()
  })

  it('warns when the serving release is outside requires', () => {
    expect(requiredRelease({ userLevel: false, version: '0.80.0', requires: '>=0.81.0', requiresMet: false })).toEqual({
      label: 'requires >=0.81.0',
      state: 'unmet',
      title: 'This project needs agnostic-ai >=0.81.0, and v0.80.0 is outside it. Run agnostic-ai sync to see the fix.',
    })
  })

  it('shows requires quietly when the serving release meets it', () => {
    expect(requiredRelease({ userLevel: true, version: '0.81.0', requires: '>=0.81.0', requiresMet: true })).toEqual({
      label: 'requires >=0.81.0',
      state: 'met',
      title: 'The user setup needs agnostic-ai >=0.81.0; v0.81.0 meets it.',
    })
  })

  it('names a build past a release as such when it is placed', () => {
    expect(requiredRelease({ userLevel: false, version: '0.106.0', devBuild: 'dev-4804ee2', requires: '>=0.81.0', requiresMet: true })?.title)
      .toBe('This project needs agnostic-ai >=0.81.0; v0.106.0 dev meets it.')
  })

  it('says a source build is not checked without naming the release it reports', () => {
    expect(requiredRelease({ userLevel: false, version: '0.91.0', requires: '>=0.81.0', requiresMet: null })).toEqual({
      label: 'requires >=0.81.0',
      state: 'unchecked',
      title: 'This project needs agnostic-ai >=0.81.0. This build is not a release, so it is not checked.',
    })
  })
})
