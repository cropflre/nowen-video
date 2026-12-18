// Only offer known schemes. These lists describe platforms, not a scan for installed apps.
export const browserPlayerNames = {
  iina: 'IINA',
  infuse: 'Infuse',
  potplayer: 'PotPlayer',
  mpv: 'MPV',
  vlc: 'VLC',
  iosVlc: 'VLC',
  android: 'Android',
}
export type BrowserPlayer = keyof typeof browserPlayerNames

export function browserPlayers(ua: string, touchPoints: number): BrowserPlayer[] {
  if (/Android/i.test(ua)) return ['android']
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/i.test(ua) && touchPoints > 1)) return ['infuse', 'iosVlc']
  if (/Macintosh|Mac OS X/i.test(ua)) return ['iina', 'infuse', 'mpv', 'vlc']
  if (/Windows/i.test(ua)) return ['potplayer', 'mpv', 'vlc']
  return ['mpv', 'vlc']
}

export function browserPlayerHref(player: BrowserPlayer, stream: string): string {
  const uri = new URL(stream)
  if (!/^https?:$/.test(uri.protocol) || uri.username || uri.password || uri.hash
    || !uri.pathname.endsWith('/player-helper/video') || !/^\?ticket=[A-Z2-7]{26}$/.test(uri.search)) {
    throw new Error('Expected a single-media playback URL')
  }
  const encoded = encodeURIComponent(uri.href)
  switch (player) {
    case 'iina': return 'iina://weblink?url=' + encoded
    case 'infuse': return 'infuse://x-callback-url/play?url=' + encoded
    case 'iosVlc': return 'vlc-x-callback://x-callback-url/stream?url=' + encoded
    case 'android': return 'intent://' + uri.host + uri.pathname + uri.search
      + '#Intent;scheme=' + uri.protocol.slice(0, -1) + ';action=android.intent.action.VIEW;type=video/*;end'
    case 'potplayer':
    case 'vlc':
    case 'mpv': return player + '://' + uri.href
  }
}
