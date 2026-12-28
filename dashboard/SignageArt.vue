<template>
  <svg viewBox="0 0 640 420" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id="glass" x2="0.5" y2="1">
        <stop stop-color="#fff" stop-opacity=".85"/><stop offset="1" stop-color="#b6ceff" stop-opacity=".12"/>
      </linearGradient>
      <linearGradient id="sky" x2=".24" y2="1">
        <stop stop-color="#4846ce"/><stop offset=".35" stop-color="#9274f3"/>
        <stop offset=".6" stop-color="#f8a5ba"/><stop offset=".79" stop-color="#ffdc99"/>
      </linearGradient>
      <linearGradient id="water" x2="0" y2="1">
        <stop stop-color="#fd99b3"/><stop offset=".45" stop-color="#b179e5"/><stop offset="1" stop-color="#5557cf"/>
      </linearGradient>
      <linearGradient id="sunset" x2="0" y2="1">
        <stop stop-color="#fffbd7"/><stop offset="1" stop-color="#ffc89e"/>
      </linearGradient>
      <linearGradient id="lagoon" x2=".3" y2="1">
        <stop stop-color="#00b5e5"/><stop offset=".45" stop-color="#70e7ef"/><stop offset=".68" stop-color="#dcffe3"/>
      </linearGradient>
      <linearGradient id="coast" x2=".24" y2="1">
        <stop stop-color="#43d2e8"/><stop offset="1" stop-color="#3172d8"/>
      </linearGradient>
      <linearGradient id="panel" x2=".45" y2="1">
        <stop stop-color="#e8ecff"/><stop offset=".5" stop-color="#9fafff"/><stop offset="1" stop-color="#6574ec"/>
      </linearGradient>
      <filter id="lift" x="-35%" y="-35%" width="180%" height="190%">
        <feDropShadow dx="3" dy="18" stdDeviation="16" flood-color="#14106c" flood-opacity=".35"/>
      </filter>
      <clipPath id="screen"><rect width="435" height="253" rx="11"/></clipPath>
      <clipPath id="poster"><rect width="126" height="196" rx="9"/></clipPath>
      <path id="pine" d="M0 0l-3 10h1l-4 9h2l-5 10h18L4 19h2l-4-9h1Z" fill="#22236d"/>
    </defs>
    <g stroke="#c3caff" stroke-width="1.2">
      <ellipse cx="327" cy="216" rx="302" ry="153" transform="rotate(-21 327 216)" opacity=".32"/>
      <ellipse cx="316" cy="228" rx="300" ry="124" transform="rotate(21 316 228)" stroke-dasharray="4 7" opacity=".5"/>
    </g>
    <g fill="#e1faff">
      <path d="M118 36q0 12 12 12-12 0-12 12 0-12-12-12 12 0 12-12M600 165q0 9 9 9-9 0-9 9 0-9-9-9 9 0 9-9M335 351q0 9 9 9-9 0-9 9 0-9-9-9 9 0 9-9"/>
      <circle cx="41" cy="218" r="3"/><circle cx="564" cy="95" r="4"/><circle cx="201" cy="392" r="3"/>
    </g>
    <g transform="translate(85 100) skewY(-6)" filter="url(#lift)">
      <rect x="-12" y="-8" width="460" height="280" rx="21" fill="#8997f2"/>
      <rect x="-9" y="-13" width="461" height="280" rx="21" fill="url(#panel)" stroke="#eff4ff" stroke-width="1.6"/>
      <g transform="translate(4 0)" clip-path="url(#screen)">
        <path fill="url(#sky)" d="M0 0h435v253H0z"/>
        <circle cx="253" cy="127" r="67" fill="#ffe2c0" opacity=".13"/>
        <circle cx="253" cy="127" r="47" fill="url(#sunset)"/>
        <g stroke="white" opacity=".7" stroke-linecap="round">
          <path d="m88 72 43-27m-13 25 12-8m197 8 34-21M190 27l1 0m-34 60h1M61 27h1m206 16h1m98 38h1"/>
          <path d="M181 115h45m-63 7h30m89-17h40m-23-8h8" stroke-width="2.5" opacity=".6"/>
        </g>
        <path d="m0 118 46-13 29 5 54-22 60 41 13-2 34 21 55-17 19-16 32 9 71-55 22 17v129H0Z" fill="#ac79d9"/>
        <path d="m0 85 48-36 72 66 25 2 48 32 44 14 66-16 18-11 38 1 36-26 40-3v118H0Z" fill="#7655c9"/>
        <path d="m0 116 38-23 42 17 42 34 33-5 65 32 64-5 56-23 18 2 42-19 35 6v81H0Z" fill="#5044b0"/>
        <path d="M0 171h435v82H0z" fill="url(#water)"/>
        <path d="M223 174h56l-24 4 14 3-46 6 36 2-64 6 37-1 48 4-50 7 28-6-44 1-27-4 24-5-7-2 27-6 7-5Z" fill="#ffe2b3" opacity=".8"/>
        <path d="M0 124q47 2 81 30t107 34l-74 6 45 4-98 8L0 191Zm435 5-65 33-29 1-51 26 78 1 67-8Z" fill="#363699"/>
        <path d="m0 158 54 18 57 33 60 6 55 38H0Zm435 9-88 30-42 6-84 50h214Z" fill="#22236d"/>
        <use href="#pine" transform="translate(20 91) scale(3)"/><use href="#pine" transform="translate(60 137) scale(2)"/>
        <use href="#pine" transform="translate(89 170) scale(1.3)"/><use href="#pine" transform="translate(118 190)"/>
        <use href="#pine" transform="translate(356 160) scale(1.5)"/><use href="#pine" transform="translate(394 106) scale(2.7)"/>
        <use href="#pine" transform="translate(419 78) scale(3.3)"/>
      </g>
    </g>
    <g transform="translate(444 151) skewY(7)" filter="url(#lift)">
      <rect x="-9" y="-9" width="145" height="218" rx="18" fill="#8597fc"/>
      <rect x="-6" y="-9" width="143" height="212" rx="16" fill="url(#panel)" stroke="#fff" stroke-width="1.5"/>
      <g clip-path="url(#poster)" transform="translate(2 0)">
        <path fill="url(#lagoon)" d="M0 0h126v196H0z"/>
        <circle cx="44" cy="72" r="23" fill="#fff3bc"/>
        <path d="M-5 106Q17 86 39 100T86 98T130 92V130H0" fill="#56c6d3"/>
        <path d="M0 111h126v85H0z" fill="url(#coast)"/>
        <path d="m126 76-20-10-11 13-7 21-9 5-12 12h59Zm-126 9 13 8 8 23 22 8-43 5Z" fill="#2981b4"/>
        <path d="M0 132h20m35 11h29m-65-5h32m40-6h14m-54-12h11m12 6h28" stroke="#a9fbf4" stroke-linecap="round"/>
        <path d="M126 94Q104 96 101 118T70 159L3 196h123Z" fill="#244799"/>
        <path d="M0 148q26 3 35 20t33 28H0Z" fill="#1e3076"/>
        <path d="m75 41 5 4 7-6m-20 13 3 2 4-3" stroke="#143479" stroke-width="1.5" stroke-linecap="round"/>
      </g>
    </g>
    <g transform="translate(50 280) skewY(-6)" filter="url(#lift)">
      <rect width="210" height="80" rx="17" fill="#292a8b" fill-opacity=".72"/>
      <rect width="210" height="80" rx="17" fill="url(#glass)" fill-opacity=".52" stroke="url(#glass)" stroke-width="2"/>
      <circle cx="41" cy="40" r="22" fill="white"/>
      <path d="M36 31q0-2 2-1l13 9q2 1 0 2l-13 9q-2 1-2-1Z" fill="#5756de"/>
      <path d="M84 30h62m-62 19h101" stroke="white" stroke-width="6" stroke-linecap="round" opacity=".38"/>
      <path d="M84 49h36" stroke="#81f3fd" stroke-width="6" stroke-linecap="round"/>
      <circle cx="122" cy="49" r="6" fill="white"/>
    </g>
    <g transform="translate(380 19) rotate(7)" filter="url(#lift)">
      <rect width="68" height="68" rx="18" fill="#5c6eed"/>
      <rect width="68" height="68" rx="18" fill="url(#glass)" fill-opacity=".45" stroke="url(#glass)" stroke-width="2"/>
      <path d="M16 28q18-17 36 0M22 35q12-11 24 0m-18 7q6-6 12 0" stroke="white" stroke-width="4" stroke-linecap="round"/>
      <circle cx="34" cy="49" r="2.8" fill="#87ffff"/>
    </g>
  </svg>
</template>
