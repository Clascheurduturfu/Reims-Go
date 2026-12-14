import type { CachedInstaller } from '../types'

// Which macOS major version a VM runs, for its icon. The release comes from
// GetVMMacOS (.reims-go-macos, written at creation: "26.7.3" or "tahoe");
// VMs without one are guessed from their name or display name.

const CODENAMES: [string, number][] = [
  ['golden gate', 27],
  ['goldengate', 27],
  ['tahoe', 26],
  ['sequoia', 15],
  ['sonoma', 14],
  ['ventura', 13],
  ['monterey', 12],
  ['bigsur', 11],
  ['big sur', 11],
  ['big-sur', 11],
]

function fromText(text: string): number | null {
  const s = text.trim().toLowerCase()
  if (!s) return null
  const ver = /^(\d{2})(?:\.\d+)*$/.exec(s)
  if (ver) return Number(ver[1])
  for (const [name, major] of CODENAMES) if (s.includes(name)) return major
  const tagged = /macos[\s_-]*(\d{2})(?!\d)/.exec(s)
  if (tagged) {
    const n = Number(tagged[1])
    if (n >= 10 && n <= 60) return n
  }
  return null
}

/** The major version (26, 15, …) from the recorded release, else from the hints. */
export function macOSMajor(release: string | undefined, ...hints: (string | undefined)[]): number | null {
  for (const text of [release, ...hints]) {
    const n = text ? fromText(text) : null
    if (n !== null) return n
  }
  return null
}

/** Infer CachedInstaller metadata quickly from a user-picked local restore/installer file. */
export function detectLocalInstaller(path: string): CachedInstaller {
  const file = path.split(/[\\/]/).pop() || path
  const isIPSW = /\.ipsw$/i.test(file)
  const verMatch = /(\d{2}\.\d+(?:\.\d+)?)/.exec(file)
  const major = verMatch ? Number(verMatch[1].split('.')[0]) : fromText(file)
  const version = verMatch ? verMatch[1] : major !== null ? String(major) : ''
  return {
    path,
    name: file,
    title: file.replace(/\.[^.]+$/, ''),
    version,
    bytes: 0,
    partial: false,
    kind: isIPSW ? 'ipsw' : 'online',
  }
}
