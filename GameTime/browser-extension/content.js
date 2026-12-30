(() => {
  const SITE_MAP = [
    { match: 'bilibili.com', label: '哔哩哔哩' },
    { match: 'youtube.com', label: 'YouTube' },
    { match: 'twitch.tv', label: 'Twitch' },
    { match: 'acfun.cn', label: 'AcFun' },
    { match: 'nicovideo.jp', label: 'ニコニコ動画' },
    { match: 'netflix.com', label: 'Netflix' },
    { match: 'disneyplus.com', label: 'Disney+' },
    { match: 'iqiyi.com', label: '爱奇艺' },
    { match: 'v.qq.com', label: '腾讯视频' },
    { match: 'youku.com', label: '优酷' },
    { match: 'douyin.com', label: '抖音' },
  ];

  function detectSite() {
    const host = location.hostname.toLowerCase();
    for (const s of SITE_MAP) {
      if (host.includes(s.match)) return s.label;
    }
    return host;
  }

  function normalizeImgUrl(raw) {
    if (!raw || typeof raw !== 'string') return '';
    let s = raw.trim();
    if (!s) return '';
    if (s.startsWith('//')) s = 'https:' + s;
    else if (s.startsWith('http://')) s = 'https://' + s.slice(7);
    if (!s.startsWith('https://')) return '';
    // 清理 B 站 og:image 自带的 @100w_100h 裁切小图后缀，还原原比例高清封面
    if (s.includes('hdslb.com') && s.includes('@')) {
      s = s.replace(/@[^/?#]+$/i, '');
    }
    return s;
  }

  function extractVideoMeta(videoEl) {
    const host = location.hostname.toLowerCase();
    let title = '';
    let author = '';
    let coverUrl = '';

    if (navigator.mediaSession && navigator.mediaSession.metadata) {
      title = navigator.mediaSession.metadata.title || '';
      author = navigator.mediaSession.metadata.artist || '';
      const arts = navigator.mediaSession.metadata.artwork;
      if (Array.isArray(arts) && arts.length > 0) {
        for (let i = arts.length - 1; i >= 0; i--) {
          const u = normalizeImgUrl(arts[i]?.src);
          if (u) {
            coverUrl = u;
            break;
          }
        }
      }
    }

    if (host.includes('bilibili.com')) {
      const h1 =
        document.querySelector('h1.video-title') ||
        document.querySelector('.mediainfo_mediaTitle__Zyiqh') ||
        document.querySelector('.media-title') ||
        document.querySelector('h1');
      if (h1 && h1.textContent.trim()) title = h1.textContent.trim();
      const up =
        document.querySelector('.up-name') ||
        document.querySelector('.membersinfo-upcard .staff-name') ||
        document.querySelector('a.up-detail-top-left-title');
      if (up && up.textContent.trim()) author = up.textContent.trim();
      if (!coverUrl) {
        const metaImg =
          document.querySelector('meta[property="og:image"]') ||
          document.querySelector('meta[itemprop="image"]');
        if (metaImg) coverUrl = normalizeImgUrl(metaImg.getAttribute('content'));
      }
    } else if (host.includes('youtube.com')) {
      const h1 = document.querySelector('ytd-watch-metadata h1 yt-formatted-string');
      if (h1 && h1.textContent.trim()) title = h1.textContent.trim();
      const ch = document.querySelector('ytd-channel-name a');
      if (ch && ch.textContent.trim()) author = ch.textContent.trim();
      if (!coverUrl) {
        const vid = new URLSearchParams(location.search).get('v');
        if (vid && /^[a-zA-Z0-9_-]{6,20}$/.test(vid)) {
          coverUrl = `https://i.ytimg.com/vi/${vid}/hqdefault.jpg`;
        }
      }
    }

    if (!coverUrl && videoEl && videoEl.poster) {
      coverUrl = normalizeImgUrl(videoEl.poster);
    }
    if (!coverUrl) {
      const og = document.querySelector('meta[property="og:image"]');
      if (og) coverUrl = normalizeImgUrl(og.getAttribute('content'));
    }

    if (!title) {
      title = (document.title || '')
        .replace(/_哔哩哔哩_bilibili$/i, '')
        .replace(/ - 哔哩哔哩$/i, '')
        .replace(/ - YouTube$/i, '')
        .replace(/ - Twitch$/i, '')
        .trim();
    }
    return { title, author, coverUrl };
  }

  function findActiveVideo() {
    const videos = Array.from(document.querySelectorAll('video'));
    let best = null;
    for (const v of videos) {
      if (!v.paused && !v.ended && v.readyState >= 2) {
        if (!best || (v.videoWidth * v.videoHeight) > (best.videoWidth * best.videoHeight)) {
          best = v;
        }
      }
    }
    return best;
  }

  let wasPlaying = false;

  function reportNow() {
    // 跳过 YouTube Music，交给音乐通道处理
    if (location.hostname.toLowerCase() === 'music.youtube.com') return;

    const v = findActiveVideo();
    if (v) {
      const { title, author, coverUrl } = extractVideoMeta(v);
      if (!title) return;
      wasPlaying = true;
      chrome.runtime.sendMessage({
        type: 'GT_VIDEO_UPDATE',
        payload: {
          playing: true,
          site: detectSite(),
          domain: location.hostname,
          title,
          author,
          coverUrl,
          currentTime: Number.isFinite(v.currentTime) ? v.currentTime : 0,
          duration: Number.isFinite(v.duration) ? v.duration : 0,
          playbackRate: Number.isFinite(v.playbackRate) && v.playbackRate > 0 ? v.playbackRate : 1,
        },
      }).catch(() => {});
    } else if (wasPlaying) {
      wasPlaying = false;
      chrome.runtime.sendMessage({
        type: 'GT_VIDEO_UPDATE',
        payload: { playing: false },
      }).catch(() => {});
    }
  }

  setInterval(reportNow, 3000);
  document.addEventListener('play', () => setTimeout(reportNow, 300), true);
  document.addEventListener('pause', () => setTimeout(reportNow, 300), true);
  document.addEventListener('seeked', () => setTimeout(reportNow, 200), true);
  document.addEventListener('ratechange', () => setTimeout(reportNow, 200), true);
  window.addEventListener('beforeunload', () => {
    if (wasPlaying) {
      chrome.runtime.sendMessage({ type: 'GT_VIDEO_UPDATE', payload: { playing: false } }).catch(() => {});
    }
  });
})();
