const PREFS_KEY = 'wike:meeting:prefs'

export interface JoinPrefs {
  audio: boolean
  video: boolean
}

export function loadJoinPrefs(): JoinPrefs {
  try {
    const saved = JSON.parse(localStorage.getItem(PREFS_KEY) ?? '{}') as Partial<JoinPrefs>
    return { audio: saved.audio ?? true, video: saved.video ?? false }
  } catch {
    return { audio: true, video: false }
  }
}

export function saveJoinPrefs(prefs: JoinPrefs) {
  localStorage.setItem(PREFS_KEY, JSON.stringify({ audio: prefs.audio, video: prefs.video }))
}

/** navigator.clipboard 仅在 HTTPS/localhost 下可用，其他情况退回 execCommand */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    const el = document.createElement('textarea')
    el.value = text
    el.style.position = 'fixed'
    el.style.opacity = '0'
    document.body.appendChild(el)
    el.select()
    const ok = document.execCommand('copy')
    el.remove()
    return ok
  }
}
