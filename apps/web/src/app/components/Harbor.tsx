import styles from "./Harbor.module.css";

const cargo = [
  ["#ac3220", "#e54c20", "#ff902b"],
  ["#b33520", "#823336", "#b83d20", "#e05422"],
  ["#573339", "#e36620", "#ffad3b", "#713135"],
  ["#a13424", "#c93c19", "#ed5821"],
  ["#63323a", "#f99d35", "#9d341f"],
  ["#b5391e", "#de5023"],
];

export function Harbor() {
  return (
    <svg className={styles.harbor} viewBox="0 0 720 200" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="sky" x2="0" y2="1">
          <stop stopColor="#ff9c5a" stopOpacity="0" />
          <stop offset=".7" stopColor="#ff9c5a" stopOpacity=".46" />
        </linearGradient>
        <linearGradient id="sun" x2="0" y2="1">
          <stop stopColor="#ffba53" />
          <stop offset="1" stopColor="#ff6832" />
        </linearGradient>
        <linearGradient id="tide" x2="1" y2=".3">
          <stop stopColor="#ffcc7d" />
          <stop offset=".55" stopColor="#ff8238" />
          <stop offset="1" stopColor="#e4491f" />
        </linearGradient>
        <linearGradient id="swell" x2="1" y2="0">
          <stop stopColor="#ff8a32" />
          <stop offset="1" stopColor="#ac321d" />
        </linearGradient>
        <g id="crane" stroke="currentColor" strokeLinejoin="round">
          <path d="M-24 0 0-85 26 0M-7-60h24L33 0M-18-20h46M-10-48h31" strokeWidth="5" />
          <path d="m-76-59 76-27 38 27m-89 0 51-27 22 27M-62-58v22h8v-22" strokeWidth="1.5" />
          <path d="M-79-60H40M-64-34h12" strokeWidth="4" />
          <path d="M19-68h19v12H19zm-35 9h12v10h-12z" fill="currentColor" />
        </g>
        <linearGradient id="hull" x2="1" y2="0">
          <stop stopColor="#352332" />
          <stop offset=".2" stopColor="#272537" />
          <stop offset=".76" stopColor="#332635" />
          <stop offset=".94" stopColor="#613236" />
          <stop offset="1" stopColor="#b54a29" />
        </linearGradient>
        <linearGradient id="keel" x2="1" y2="0">
          <stop stopColor="#8b2823" />
          <stop offset=".8" stopColor="#da3c1f" />
          <stop offset="1" stopColor="#ff7b2c" />
        </linearGradient>
        <g id="container">
          <path d="M0 0h22v6.5H0z" />
          <path d="M0 0h2v6H0zm0 6h22v.5H0z" fill="#291e2d" opacity=".48" />
          <path d="M3.5 3.3h17" stroke="#371f29" strokeWidth="4.5" strokeDasharray=".8 1.2" opacity=".3" />
          <path d="M2 0h20v6h-1V.7H2z" fill="#ffdc8a" opacity=".53" />
        </g>
        <g id="bridge-deck">
          <path d="M289 0h22v1h-22z" fill="#986046" />
          <path d="M292 3h16" stroke="#392d36" strokeWidth="1.8" strokeDasharray="2 2.5" />
          <path d="M310 3h4" stroke="#945136" strokeWidth="1.5" strokeDasharray="1.2 1" />
        </g>
      </defs>
      <path fill="url(#sky)" d="M0 0h720v200H0z" />
      <circle className={styles.sun} cx="447" cy="104" r="72" fill="url(#sun)" />
      <path d="M267 68h145c-18-5-33-3-38-7-11-8-17-10-34-5-7-2-22-1-33 6zm197 11h96l-20-3c-11-8-28-8-38-2z" fill="#ffe4bd" opacity=".65" />
      <path d="M256 56q6-3 14 4 3-7 12-7m-45 21q5-2 9 2 2-5 9-5m39-31q4-2 8 3 3-5 8-4" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
      <path fill="#ef8a54" fillOpacity=".6" d="M0 143c115-4 152-26 210-31s74 28 126 20 98-24 130-19 58-24 131-29L720 64v100H0z" />
      <g color="#b95130">
        <use href="#crane" transform="translate(564 142) scale(.81)" opacity=".72" />
        <use href="#crane" transform="translate(639 144) scale(1.38)" />
        <use href="#crane" transform="translate(716 142) scale(1.07)" />
      </g>
      <path fill="#923621" d="M519 141h65v-9h14v-7h25v6h27v-16h24v-6h18v14h28v24H519z" />
      <path fill="url(#tide)" d="M0 144c220-17 277 5 431-3s201 6 289-4v63H0z" />
      <path fill="#ffe09a" d="m468 147 44-1-19 2zm-64 7 54-1 28 2-68 1zm-11 5 51-1 42 1-19 2h-67z" />
      <g className={styles.ship}>
        <path fill="#7f2821" opacity=".65" d="M270 147h201l-19 5-68 1 36 1-10 2-65-1 25-2-58-1z" />
        <path fill="#3d2830" d="M263 126v-6h10v-5h6l-3-17h10l3 14h4v14z" />
        <path fill="#de5024" d="M277 102h10l1 7h-10z" />
        <path fill="#532e2b" d="m276 98-1-4h3l1 4zm5 0-1-5h3l1 5z" />
        <path fill="#bc7c59" d="M281 125v-10h6v-9h3v-9h20l5 2v26z" />
        <path fill="#ffe5b4" d="M290 96h20v29h-24v-9h4z" />
        <path fill="#ffb361" d="M310 96h4v28h-4z" />
        <path fill="#aa6447" opacity=".62" d="M290 99h22l-22 5zm0 6v12h-4v7h6l8-7h-8v-9z" />
        <use href="#bridge-deck" y="100" />
        <use href="#bridge-deck" y="106" />
        <use href="#bridge-deck" y="112" />
        <path d="M284 117h30m-27-14v14m-2-9h4m-6 3h5" stroke="#5c3833" strokeWidth="1" />
        <path fill="#fff0cb" d="M285 98v-2h3l-1-5h28l-1 5h3v2z" />
        <path fill="#302936" d="M286 90h30v1.6h-30zm3 2.6h24l-.7 3.2h-22.5zM284 98h33v1h-33z" />
        <path d="M293 92v4m4-4v4m4-4v4m4-4v4m4-4v4" stroke="#ffda9b" />
        <path d="M289 90V80m11 10V69m-5 8h10m-12 6h15m2 7V79m3 11v-6" stroke="#3d2a33" strokeWidth=".9" />
        <path d="m295 90 5-15 5 15m-16-10-8 18m19-23 10 15" stroke="#653a36" strokeWidth=".55" />
        <path d="M299 72h2m-4 10h6m4 4h6" stroke="#3d2a33" strokeWidth="1.8" />
        <path fill="#fff2cd" stroke="#4b3034" strokeWidth=".65" d="M287 90v-3a2.5 2.5 0 0 1 5 0v3z" />
        <path fill="#452735" d="M292 119h15l-2 5h-11z" />
        <path fill="#f86520" d="M293 120h2l2-2h6l3 2-2 2h-9z" />
        <path fill="#492830" d="M314 120h136v8H314z" />
        {cargo.map((stack, column) => stack.map((fill, row) => (
          <use key={row} href="#container" x={315 + column * 23} y={118 - row * 7} fill={fill} />
        )))}
        <path d="M260 125v-5h13m-6 0v5m189-5v-5l24-2v4m-18-3v5m7-5v4m6-4v3m-11-3V98m-3 5h6" stroke="#502c32" strokeWidth=".9" />
        <path d="m452 115 12-14 14 12m-14-5 6 6" stroke="#68342c" strokeWidth=".6" />
        <path d="M464 99q-4 0-7-2l-3 2q5 3 10 2z" fill="#ba331b" />
        <path fill="url(#hull)" d="m257 123 26 1h155l7-5 39-3c-1 5-5 9-7 14-3 6-3 13-10 20H278l-7-9-10-5z" />
        <path fill="#141b2b" opacity=".6" d="M258 125h181l-10 3-131 1-30 3 5 6-12-3zm171 17c29-3 40-12 50-20-5 12-4 14-9 22z" />
        <path d="M261 134q25 7 82 8h-70zm171-9 14-4 33-4-31 7z" fill="#a85234" opacity=".42" />
        <path fill="url(#keel)" d="M272 142h202l-5 6c6-1 7 1 4 3H280z" />
        <path d="M260 123h22m31 1h126l6-5 38-3m-54 26h44" stroke="#ffb454" strokeWidth=".8" />
        <path d="M266 128h8m2 0h3m158 0h8m2 0h2m-2 8h3" stroke="#ffdc95" strokeWidth="1.2" />
        <path d="M289 129h21m12 0h105" stroke="#ffcb85" strokeDasharray="1 4" opacity=".76" />
        <path d="M270 124v-5m-11 0h19m-15 0v4m16-5v5m178-6 23-2" stroke="#352436" strokeWidth=".6" />
        <path d="M461 124h5l-1 3h-3z" fill="#201e2d" stroke="#ec9254" strokeWidth=".7" />
        <path d="M464 127v4m-3-2 3 3 3-3" stroke="#251f2d" strokeWidth="1.4" />
        <path fill="#ffefbc" d="m397 150 50-2 6-2 8 1 3-2 6 1q6-7 13-5l-7 3 3 1-6 2 10 1-22 2z" />
        <path fill="#ffbf61" d="m423 152 29-2 11 1 6-2h18l-20 3z" />
        <path d="M476 140h2m4 3h5m-26 1h4m-25 2h6m22 8h14" stroke="#fff1c3" strokeWidth="1.2" strokeLinecap="round" />
      </g>
      <path className={styles.wave} fill="url(#swell)" d="M0 169c157-58 305-13 422-9s190-6 298-15v55H0z" />
      <path className={styles.wave} fill="url(#tide)" d="M0 170c261-58 276 60 720-11v41H0z" />
      <g className={styles.ship}>
        <path fill="#ffcc7d" d="m218 144 29-1 13 2 9-2 8 2 11-1 9 3 26 3-34-1-22-3-7 1z" />
        <path fill="#ffedb5" d="m248 146 19-2 9-3 5 2 6-1 6 3 15 2-30-1-5-1zm-23 2 20-1 14 2zm66 3 32-1 22 2z" />
      </g>
      <path fill="url(#swell)" d="M130 200c233-64 380 19 590-30v30z" />
    </svg>
  );
}
