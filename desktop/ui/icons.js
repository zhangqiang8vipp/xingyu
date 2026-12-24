/* =========================================================================
   星屿 XINGYU — Icons, 12 Official Inline CLI Brand SVGs, Avatars & QR
   Zero emojis, zero broken relative <img> paths.
========================================================================= */
(function (root) {
  "use strict";

  const BRANDS = {
    claude: {
      name: "Claude",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#D97757" d="M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z"/></svg>',
    },
    "claude-zh": {
      name: "Claude ZH",
      svg: '<svg class="brand-ico" viewBox="0 0 128 128"><rect width="128" height="128" rx="28" fill="#D97757"/><g transform="translate(64,60)" stroke="#FAF9F5" stroke-width="8.5" stroke-linecap="round"><line x1="0" y1="-34" x2="0" y2="34"/><line x1="-34" y1="0" x2="34" y2="0"/><line x1="-24" y1="-24" x2="24" y2="24"/><line x1="24" y1="-24" x2="-24" y2="24"/><line x1="-13" y1="-31" x2="13" y2="31" stroke-width="6"/><line x1="31" y1="-13" x2="-31" y2="13" stroke-width="6"/></g><circle cx="64" cy="60" r="10" fill="#FAF9F5"/><rect x="62" y="78" width="60" height="42" rx="12" fill="#1F1E1D" stroke="#FAF9F5" stroke-width="4"/><text x="92" y="107" text-anchor="middle" font-family="system-ui,Segoe UI,Arial,sans-serif" font-weight="800" font-size="25" fill="#FAF9F5">ZH</text></svg>',
    },
    codex: {
      name: "Codex",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="currentColor" d="M9.205 8.658v-2.26c0-.19.072-.333.238-.428l4.543-2.616c.619-.357 1.356-.523 2.117-.523 2.854 0 4.662 2.212 4.662 4.566 0 .167 0 .357-.024.547l-4.71-2.759a.797.797 0 00-.856 0l-5.97 3.473zm10.609 8.8V12.06c0-.333-.143-.57-.429-.737l-5.97-3.473 1.95-1.118a.433.433 0 01.476 0l4.543 2.617c1.309.76 2.189 2.378 2.189 3.948 0 1.808-1.07 3.473-2.76 4.163zM7.802 12.703l-1.95-1.142c-.167-.095-.239-.238-.239-.428V5.899c0-2.545 1.95-4.472 4.591-4.472 1 0 1.927.333 2.712.928L8.23 5.067c-.285.166-.428.404-.428.737v6.898zM12 15.128l-2.795-1.57v-3.33L12 8.658l2.795 1.57v3.33L12 15.128zm1.796 7.23c-1 0-1.927-.332-2.712-.927l4.686-2.712c.285-.166.428-.404.428-.737v-6.898l1.974 1.142c.167.095.238.238.238.428v5.233c0 2.545-1.974 4.472-4.614 4.472zm-5.637-5.303l-4.544-2.617c-1.308-.761-2.188-2.378-2.188-3.948A4.482 4.482 0 014.21 6.327v5.423c0 .333.143.571.428.738l5.947 3.449-1.95 1.118a.432.432 0 01-.476 0zm-.262 3.9c-2.688 0-4.662-2.021-4.662-4.519 0-.19.024-.38.047-.57l4.686 2.71c.286.167.571.167.856 0l5.97-3.448v2.26c0 .19-.07.333-.237.428l-4.543 2.616c-.619.357-1.356.523-2.117.523zm5.899 2.83a5.947 5.947 0 005.827-4.756C22.287 18.339 24 15.84 24 13.296c0-1.665-.713-3.282-1.998-4.448.119-.5.19-.999.19-1.498 0-3.401-2.759-5.947-5.946-5.947-.642 0-1.26.095-1.88.31A5.962 5.962 0 0010.205 0a5.947 5.947 0 00-5.827 4.757C1.713 5.447 0 7.945 0 10.49c0 1.666.713 3.283 1.998 4.448-.119.5-.19 1-.19 1.499 0 3.401 2.759 5.946 5.946 5.946.642 0 1.26-.095 1.88-.309a5.96 5.96 0 004.162 1.713z"/></svg>',
    },
    gemini: {
      name: "Gemini",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#3186FF" d="M20.616 10.835a14.147 14.147 0 01-4.45-3.001 14.111 14.111 0 01-3.678-6.452.503.503 0 00-.975 0 14.134 14.134 0 01-3.679 6.452 14.155 14.155 0 01-4.45 3.001c-.65.28-1.318.505-2.002.678a.502.502 0 000 .975c.684.172 1.35.397 2.002.677a14.147 14.147 0 014.45 3.001 14.112 14.112 0 013.679 6.453.502.502 0 00.975 0c.172-.685.397-1.351.677-2.003a14.145 14.145 0 013.001-4.45 14.113 14.113 0 016.453-3.678.503.503 0 000-.975 13.245 13.245 0 01-2.003-.678z"/></svg>',
    },
    grok: {
      name: "Grok",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="currentColor" d="M9.27 15.29l7.978-5.897c.391-.29.95-.177 1.137.272.98 2.369.542 5.215-1.41 7.169-1.951 1.954-4.667 2.382-7.149 1.406l-2.711 1.257c3.889 2.661 8.611 2.003 11.562-.953 2.341-2.344 3.066-5.539 2.388-8.42l.006.007c-.983-4.232.242-5.924 2.75-9.383.06-.082.12-.164.179-.248l-3.301 3.305v-.01L9.267 15.292M7.623 16.723c-2.792-2.67-2.31-6.801.071-9.184 1.761-1.763 4.647-2.483 7.166-1.425l2.705-1.25a7.808 7.808 0 00-1.829-1A8.975 8.975 0 005.984 5.83c-2.533 2.536-3.33 6.436-1.962 9.764 1.022 2.487-.653 4.246-2.34 6.022-.599.63-1.199 1.259-1.682 1.925l7.62-6.815"/></svg>',
    },
    qwen: {
      name: "Qwen",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#4F46E5" d="M19.713 2.825h-5.907c0-.251-.066-.503-.196-.728L12.819.728A1.46 1.46 0 0 0 11.559 0h-1.58c-.52 0-1 .275-1.26.728l-2.42 4.19a1.45 1.45 0 0 0 0 1.453l.791 1.37c.26.448.74.727 1.26.727h11.36c.52 0 1-.275 1.26-.728l.79-1.37a1.45 1.45 0 0 0 0-1.451l-.79-1.37a1.46 1.46 0 0 0-1.26-.728zM.195 9.905l2.951 5.115a1.46 1.46 0 0 0-.531.531l-.791 1.37a1.45 1.45 0 0 0 0 1.452l.79 1.37c.26.448.74.727 1.26.727h4.84c.52 0 1-.275 1.26-.728l.79-1.37a1.45 1.45 0 0 0 0-1.451L5.086 7.083a1.46 1.46 0 0 0-1.26-.728h-1.58c-.52 0-1 .276-1.26.728l-.79 1.37a1.45 1.45 0 0 0 0 1.452m15.888 13.367 2.951-5.115c.217.125.469.196.728.196h1.582c.52 0 1-.275 1.26-.728l.79-1.37a1.45 1.45 0 0 0 0-1.451l-2.42-4.191a1.46 1.46 0 0 0-1.259-.728h-1.582c-.52 0-1 .276-1.259.728l-5.678 9.838a1.45 1.45 0 0 0 0 1.452l.79 1.37c.26.448.74.727 1.26.727h1.582c.52 0 1-.275 1.26-.728z"/></svg>',
    },
    kimi: {
      name: "Kimi",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#1783FF" d="M21.846 0a1.923 1.923 0 110 3.846H20.15a.226.226 0 01-.227-.226V1.923C19.923.861 20.784 0 21.846 0z"/><path fill="currentColor" d="M11.065 11.199l7.257-7.2c.137-.136.06-.41-.116-.41H14.3a.164.164 0 00-.117.051l-7.82 7.756c-.122.12-.302.013-.302-.179V3.82c0-.127-.083-.23-.185-.23H3.186c-.103 0-.186.103-.186.23V19.77c0 .128.083.23.186.23h2.69c.103 0 .186-.102.186-.23v-3.25c0-.069.025-.135.069-.178l2.424-2.406a.158.158 0 01.205-.023l6.484 4.772a7.677 7.677 0 003.453 1.283c.108.012.2-.095.2-.23v-3.06c0-.117-.07-.212-.164-.227a5.028 5.028 0 01-2.027-.807l-5.613-4.064c-.117-.078-.132-.279-.028-.381z"/></svg>',
    },
    agy: {
      name: "Antigravity",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#3186FF" d="M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"/></svg>',
    },
    dsh: {
      name: "DeepSeek",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="#4D6BFE" d="M23.748 4.482c-.254-.124-.364.113-.512.234-.051.039-.094.09-.137.136-.372.397-.806.657-1.373.626-.829-.046-1.537.214-2.163.848-.133-.782-.575-1.248-1.247-1.548-.352-.156-.708-.311-.955-.65-.172-.241-.219-.51-.305-.774-.055-.16-.11-.323-.293-.35-.2-.031-.278.136-.356.276-.313.572-.434 1.202-.422 1.84.027 1.436.633 2.58 1.838 3.393.137.093.172.187.129.323-.082.28-.18.552-.266.833-.055.179-.137.217-.329.14a5.526 5.526 0 01-1.736-1.18c-.857-.828-1.631-1.742-2.597-2.458a11.365 11.365 0 00-.689-.471c-.985-.957.13-1.743.388-1.836.27-.098.093-.432-.779-.428-.872.004-1.67.295-2.687.684a3.055 3.055 0 01-.465.137 9.597 9.597 0 00-2.883-.102c-1.885.21-3.39 1.102-4.497 2.623C.082 8.606-.231 10.684.152 12.85c.403 2.284 1.569 4.175 3.36 5.653 1.858 1.533 3.997 2.284 6.438 2.14 1.482-.085 3.133-.284 4.994-1.86.47.234.962.327 1.78.397.63.059 1.236-.03 1.705-.128.735-.156.684-.837.419-.961-2.155-1.004-1.682-.595-2.113-.926 1.096-1.296 2.746-2.642 3.392-7.003.05-.347.007-.565 0-.845-.004-.17.035-.237.23-.256a4.173 4.173 0 001.545-.475c1.396-.763 1.96-2.015 2.093-3.517.02-.23-.004-.467-.247-.588zM11.581 18c-2.089-1.642-3.102-2.183-3.52-2.16-.392.024-.321.471-.235.763.09.288.207.486.371.739.114.167.192.416-.113.603-.673.416-1.842-.14-1.897-.167-1.361-.802-2.5-1.86-3.301-3.307-.774-1.393-1.224-2.887-1.298-4.482-.02-.386.093-.522.477-.592a4.696 4.696 0 011.529-.039c2.132.312 3.946 1.265 5.468 2.774.868.86 1.525 1.887 2.202 2.891.72 1.066 1.494 2.082 2.48 2.914.348.292.625.514.891.677-.802.09-2.14.11-3.054-.614zm1-6.44a.306.306 0 01.415-.287.302.302 0 01.2.288.306.306 0 01-.31.307.303.303 0 01-.304-.308zm3.11 1.596c-.2.081-.399.151-.59.16a1.245 1.245 0 01-.798-.254c-.274-.23-.47-.358-.552-.758a1.73 1.73 0 01.016-.588c.07-.327-.008-.537-.239-.727-.187-.156-.426-.199-.688-.199a.559.559 0 01-.254-.078c-.11-.054-.2-.19-.114-.358.028-.054.16-.186.192-.21.356-.202.767-.136 1.146.016.352.144.618.408 1.001.782.391.451.462.576.685.914.176.265.336.537.445.848.067.195-.019.354-.25.452z"/></svg>',
    },
    opencode: {
      name: "OpenCode",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="currentColor" fill-rule="evenodd" d="M16 6H8v12h8V6zm4 16H4V2h16v20z"/></svg>',
    },
    hermes: {
      name: "Hermes",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path fill="none" stroke="#10B981" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" d="M4 12h4l3-7 4 14 2-7h3"/></svg>',
    },
    openclaw: {
      name: "OpenClaw",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><path d="M12 2.568c-6.33 0-9.495 5.275-9.495 9.495 0 4.22 3.165 8.44 6.33 9.494v2.11h2.11v-2.11s1.055.422 2.11 0v2.11h2.11v-2.11c3.165-1.055 6.33-5.274 6.33-9.494S18.33 2.568 12 2.568z" fill="#EF4444"/><path d="M3.56 9.953C.396 8.898-.66 11.008.396 13.118c1.055 2.11 3.164 1.055 4.22-1.055.632-1.477 0-2.11-1.056-2.11z" fill="#DC2626"/><path d="M20.44 9.953c3.164-1.055 4.22 1.055 3.164 3.165-1.055 2.11-3.164 1.055-4.22-1.055-.632-1.477 0-2.11 1.056-2.11z" fill="#DC2626"/><circle cx="8.9" cy="7.9" r="1.15" fill="#050810"/><circle cx="15.1" cy="7.9" r="1.15" fill="#050810"/></svg>',
    },
    agent: {
      name: "Custom Agent",
      svg: '<svg class="brand-ico" viewBox="0 0 24 24"><rect x="4.2" y="7.2" width="15.6" height="12.2" rx="4.2" fill="none" stroke="currentColor" stroke-width="1.9"/><path d="M12 3.2v4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/><circle cx="12" cy="2.9" r="1.3" fill="currentColor"/><circle cx="9" cy="13.1" r="1.25" fill="currentColor"/><circle cx="15" cy="13.1" r="1.25" fill="currentColor"/></svg>',
    },
  };

  const I = {
    chevR: '<svg class="sf chev" viewBox="0 0 24 24"><path d="m9 6 6 6-6 6"/></svg>',
    chevD: '<svg class="sf chev" viewBox="0 0 24 24"><path d="m6 9 6 6 6-6"/></svg>',
    check: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px;stroke-width:2.3"><path d="m5 12 5 5L20 7"/></svg>',
    term: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m7 9 3 3-3 3M12 15h5"/></svg>',
    file: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/></svg>',
    book: '<svg class="sf" viewBox="0 0 24 24" style="width:14px;height:14px"><path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v16H6.5A2.5 2.5 0 0 0 4 21.5z"/><path d="M4 19.5V5.5"/></svg>',
    folder: '<svg class="sf" viewBox="0 0 24 24"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></svg>',
    sun: '<svg class="sf" viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
    moon: '<svg class="sf" viewBox="0 0 24 24"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
    mute: '<svg class="sf mute-ico" viewBox="0 0 24 24"><path d="M11 5 6 9H2v6h4l5 4z"/><path d="m22 9-6 6M16 9l6 6"/></svg>',
    reply: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><path d="M9 17 4 12l5-5"/><path d="M20 18v-2a4 4 0 0 0-4-4H4"/></svg>',
    pin: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><path d="m12 17 0 5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/></svg>',
    close: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><path d="M18 6 6 18M6 6l12 12"/></svg>',
    plus: '<svg class="sf" viewBox="0 0 24 24"><path d="M12 5v14M5 12h14"/></svg>',
    search: '<svg class="sf" viewBox="0 0 24 24"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>',
    copy: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>',
    undo: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><path d="M3 7v6h6"/><path d="M21 17a9 9 0 0 0-9-9 9 9 0 0 0-6 2.3L3 13"/></svg>',
    star: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>',
    starFill: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px;fill:currentColor"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>',
    globe: '<svg class="sf" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/></svg>',
    users: '<svg class="sf" viewBox="0 0 24 24"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/></svg>',
    sliders: '<svg class="sf" viewBox="0 0 24 24"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M2 14h4M10 8h4M18 16h4"/></svg>',
    cpu: '<svg class="sf" viewBox="0 0 24 24"><rect x="6" y="6" width="12" height="12" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/></svg>',
    branch: '<svg class="sf" viewBox="0 0 24 24"><circle cx="6" cy="6" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="6" cy="18" r="2.5"/><path d="M6 8.5v7M18 8.5a6.5 6.5 0 0 1-6.5 6.5H8.5"/></svg>',
    layers: '<svg class="sf" viewBox="0 0 24 24"><path d="m12 2 9 5-9 5-9-5z"/><path d="m3 12 9 5 9-5M3 17l9 5 9-5"/></svg>',
    shield: '<svg class="sf" viewBox="0 0 24 24"><path d="M12 2 4 5.5v6c0 5 3.4 9.5 8 10.5 4.6-1 8-5.5 8-10.5v-6z"/><path d="m9 12 2 2 4-4"/></svg>',
    gauge: '<svg class="sf" viewBox="0 0 24 24"><path d="M12 14 16 9"/><path d="M3.5 17a9 9 0 1 1 17 0"/></svg>',
    wifi: '<svg class="sf" viewBox="0 0 24 24"><path d="M5 12.55a11 11 0 0 1 14.08 0M1.42 9a16 16 0 0 1 21.16 0M8.53 16.11a6 6 0 0 1 6.95 0M12 20h.01"/></svg>',
    refresh: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/></svg>',
    chat: '<svg class="sf" viewBox="0 0 24 24"><path d="M21 11.5a8.4 8.4 0 0 1-.9 3.8A8.5 8.5 0 0 1 12.5 20a8.4 8.4 0 0 1-3.8-.9L3 21l1.9-5.7a8.4 8.4 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.4 8.4 0 0 1 3.8-.9h.5a8.5 8.5 0 0 1 8 8z"/></svg>',
    trash: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/></svg>',
    gear: '<svg class="sf" viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.77 1.02 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>',
    diff: '<svg class="sf" viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M12 4v16"/></svg>',
    info: '<svg class="sf" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 16v-4M12 8h.01"/></svg>',
    download: '<svg class="sf" viewBox="0 0 24 24" style="width:13px;height:13px"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3"/></svg>',
    lock: '<svg class="sf" viewBox="0 0 24 24" style="width:12px;height:12px"><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>',
  };

  const mkM = (id, tier, cat, def = false) => ({ id, tier, cat, def });
  const CATALOG = {
    codex: [
      mkM("gpt-5.3-codex", "默认", "flag", true),
      mkM("gpt-5.3-codex-high", "400K·High", "flag"),
      mkM("gpt-5.3-codex-xhigh", "400K·Max", "flag"),
      mkM("gpt-5.2", "400K", "flag"),
      mkM("gpt-5.2-pro", "Pro", "flag"),
      mkM("gpt-5.2-mini", "Fast", "fast"),
      mkM("o4-mini-high", "200K·High", "flag"),
      mkM("o3-pro", "200K·Pro", "flag"),
      mkM("o3", "200K", "flag"),
      mkM("gpt-4.1", "1M", "fast"),
      mkM("gpt-4.1-mini", "1M·Fast", "fast"),
      mkM("codex-mini-latest", "Low-Cost", "fast"),
    ],
    claude: [
      mkM("claude-opus-4-6", "默认", "flag", true),
      mkM("claude-opus-4-6-thinking", "Think", "flag"),
      mkM("claude-opus-4-5", "200K", "flag"),
      mkM("claude-sonnet-4-6", "200K·Pro", "flag"),
      mkM("claude-sonnet-4-5", "1M·Beta", "flag"),
      mkM("claude-sonnet-4-5-think", "Think", "flag"),
      mkM("claude-sonnet-4", "200K", "fast"),
      mkM("claude-haiku-4-5", "Fast", "fast"),
      mkM("claude-haiku-3-5", "UltraFast", "fast"),
      mkM("claude-3-7-sonnet", "Legacy", "fast"),
    ],
    agy: [
      mkM("gemini-3-pro-high", "默认", "flag", true),
      mkM("gemini-3-pro-medium", "1M·Bal", "flag"),
      mkM("gemini-3-pro-low", "1M·Fast", "fast"),
      mkM("gemini-3-flash", "1M·Flash", "fast"),
      mkM("orchestrator-neon", "Plan", "flag"),
      mkM("orchestrator-carbon", "Exec", "flag"),
      mkM("gemini-2.5-pro", "1M", "flag"),
      mkM("gemini-2.5-flash", "Fast", "fast"),
      mkM("gemini-2.5-flash-lite", "Tiny", "fast"),
      mkM("claude-opus-4-6-agy", "Bridge", "flag"),
    ],
    gemini: [
      mkM("gemini-2.5-pro", "默认", "flag", true),
      mkM("gemini-2.5-pro-preview", "1M·Think", "flag"),
      mkM("gemini-2.5-flash", "1M·Fast", "fast"),
      mkM("gemini-2.5-flash-lite", "Tiny", "fast"),
      mkM("gemini-3-pro-exp", "Exp", "flag"),
      mkM("gemini-3-flash-exp", "Fast", "fast"),
      mkM("gemini-2.0-pro-exp", "2M", "flag"),
      mkM("gemini-2.0-flash", "Fast", "fast"),
      mkM("gemini-2.0-flash-thinking", "Think", "flag"),
      mkM("gemini-1.5-pro", "2M", "fast"),
    ],
    grok: [
      mkM("grok-4.1-reasoning", "默认", "flag", true),
      mkM("grok-4.1", "256K", "flag"),
      mkM("grok-4.1-fast", "Fast", "fast"),
      mkM("grok-4-heavy", "Heavy", "flag"),
      mkM("grok-4", "256K", "flag"),
      mkM("grok-3-beta", "128K", "fast"),
      mkM("grok-3-mini-high", "High", "fast"),
      mkM("grok-3-mini", "Fast", "fast"),
      mkM("grok-code-fast-1", "Code", "fast"),
      mkM("grok-2-1212", "Legacy", "fast"),
    ],
    qwen: [
      mkM("qwen3-coder-480b", "默认", "flag", true),
      mkM("qwen3-coder-plus", "1M·Code", "flag"),
      mkM("qwen3-max", "256K", "flag"),
      mkM("qwen3-235b-a22b", "MoE", "flag"),
      mkM("qwen3-32b", "Local", "fast"),
      mkM("qwen3-14b", "Fast", "fast"),
      mkM("qwen2.5-coder-32b", "Code", "fast"),
      mkM("qwen2.5-max", "128K", "flag"),
      mkM("qwq-32b", "Think", "flag"),
      mkM("qwen-turbo-latest", "1M·Fast", "fast"),
    ],
    kimi: [
      mkM("kimi-k2-thinking", "默认", "flag", true),
      mkM("kimi-k2-0905", "256K", "flag"),
      mkM("kimi-k2-turbo", "Fast", "fast"),
      mkM("kimi-k1.5-long", "2M", "flag"),
      mkM("moonshot-v1-auto", "Auto", "fast"),
      mkM("moonshot-v1-128k", "128K", "fast"),
      mkM("moonshot-v1-32k", "32K", "fast"),
      mkM("moonshot-v1-8k", "Fast", "fast"),
      mkM("kimi-vl-a3b", "Vision", "fast"),
      mkM("kimi-dev-72b", "Code", "flag"),
    ],
    dsh: [
      mkM("deepseek-r1-0528", "默认", "flag", true),
      mkM("deepseek-v3.2-exp", "128K", "flag"),
      mkM("deepseek-v3.1", "Code", "flag"),
      mkM("deepseek-v3-0324", "Fast", "fast"),
      mkM("deepseek-coder-v2.5", "Code", "fast"),
      mkM("deepseek-r1-distill", "Local", "fast"),
      mkM("deepseek-r1-70b", "70B", "flag"),
      mkM("deepseek-r1-32b", "32B", "fast"),
      mkM("deepseek-chat", "Auto", "fast"),
      mkM("deepseek-reasoner", "Think", "flag"),
    ],
  };

  const AVATAR_PALETTE = [
    "var(--av-fg-0)", "var(--av-fg-1)", "var(--av-fg-2)",
    "var(--av-fg-3)", "var(--av-fg-4)", "var(--av-fg-5)",
  ];
  const ORG_COLORS = ["#1462d5", "#16794c", "#8a5a00", "#5d4f82", "#1c5d69", "#872e46"];

  function hashStr(s) {
    let h = 0;
    const str = String(s || "");
    for (let i = 0; i < str.length; i++) h = (h * 31 + str.charCodeAt(i)) >>> 0;
    return h;
  }

  function esc(s) {
    return String(s == null ? "" : s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function avatarToneIdx(seed) {
    return hashStr(seed) % 6;
  }

  function avatarColor(seed) {
    return `var(--av-bg-${avatarToneIdx(seed)})`;
  }

  function orgColor(seed, idx) {
    if (typeof idx === "number") return ORG_COLORS[idx % ORG_COLORS.length];
    return ORG_COLORS[hashStr(seed) % ORG_COLORS.length];
  }

  function avatarChar(name) {
    const t = String(name || "?").trim();
    if (!t) return "?";
    return t.slice(0, 1).toUpperCase();
  }

  function resolveCliBrand(raw) {
    const k = String(raw || "").toLowerCase().trim();
    if (!k) return "agent";
    if (k === "claude-zh" || k === "claude_zh" || k === "claude-us" || k.includes("claude-zh") || k.includes("claude-us")) return "claude-zh";
    if (k.includes("claude")) return "claude";
    if (k.includes("codex") || k.includes("gpt") || k.includes("openai")) return "codex";
    if (k.includes("agy") || k.includes("antigravity")) return "agy";
    if (k.includes("gemini")) return "gemini";
    if (k.includes("grok")) return "grok";
    if (k.includes("qwen")) return "qwen";
    if (k.includes("kimi") || k.includes("moonshot")) return "kimi";
    if (k.includes("dsh") || k.includes("deepseek")) return "dsh";
    if (k.includes("opencode")) return "opencode";
    if (k.includes("hermes")) return "hermes";
    if (k.includes("openclaw")) return "openclaw";
    return "agent";
  }

  function bSvg(fam, sz = 13) {
    const b = BRANDS[resolveCliBrand(fam)] || BRANDS.agent;
    return b.svg.replace('<svg class="brand-ico"', `<svg class="brand-ico" width="${sz}" height="${sz}"`);
  }

  const realModelState = {
    active: false,
    localModels: {},
    defaultModels: {},
  };

  function setRealModels(localModelsMap, defaultModelsMap, isRealDesktop) {
    realModelState.active = Boolean(isRealDesktop);
    realModelState.localModels = (localModelsMap && typeof localModelsMap === "object") ? localModelsMap : {};
    realModelState.defaultModels = (defaultModelsMap && typeof defaultModelsMap === "object") ? defaultModelsMap : {};
  }

  function getModelsForBrand(fam, extraModels) {
    const rawKey = String(fam || "").toLowerCase().trim();
    const key = resolveCliBrand(fam);
    if (realModelState.active) {
      const realList = [];
      const seen = new Set();
      const defModel = String(
        realModelState.defaultModels[rawKey] ||
        realModelState.defaultModels[key] ||
        (key === "claude-zh" ? (realModelState.defaultModels["claude-us"] || realModelState.defaultModels.claude) : "") ||
        ""
      ).trim();
      const push = (id, tier, def = false) => {
        const clean = String(id || "").trim();
        if (!clean || seen.has(clean.toLowerCase())) return;
        seen.add(clean.toLowerCase());
        realList.push({
          id: clean,
          tier: def ? "本机默认" : tier,
          cat: /mini|flash|haiku|fast|lite|turbo/i.test(clean) ? "fast" : "flag",
          def: Boolean(def),
        });
      };
      if (defModel) push(defModel, "本机默认", true);
      const localArr =
        realModelState.localModels[rawKey] ||
        realModelState.localModels[key] ||
        (key === "claude-zh" ? (realModelState.localModels["claude-us"] || realModelState.localModels.claude) : null) ||
        [];
      if (Array.isArray(localArr)) {
        localArr.forEach((m, idx) => push(m, idx === 0 && !defModel ? "本机默认" : "本机", idx === 0 && !defModel));
      }
      if (Array.isArray(extraModels)) {
        extraModels.forEach((m) => push(m, "远端", false));
      }
      return realList;
    }
    const base = (CATALOG[key] || (key === "claude-zh" ? CATALOG.claude : null) || CATALOG.codex).map((m) => ({ ...m }));
    const seen = new Set(base.map((m) => m.id.toLowerCase()));
    if (Array.isArray(extraModels)) {
      extraModels.forEach((id) => {
        const clean = String(id || "").trim();
        if (clean && !seen.has(clean.toLowerCase())) {
          seen.add(clean.toLowerCase());
          base.unshift({ id: clean, tier: "自定义", cat: "flag", def: false });
        }
      });
    }
    return base;
  }

  function renderHumanAvatar(name, seed, size = 34, online = false) {
    const ch = esc(avatarChar(name));
    const tone = avatarToneIdx(seed || name);
    const dot = online ? '<span class="ava-dot on"></span>' : "";
    return `<span class="ava-wrap" style="width:${size}px;height:${size}px"><span class="ava ava-round ava-t${tone}" style="width:${size}px;height:${size}px;font-size:${Math.max(12, Math.round(size * 0.4))}px">${ch}</span>${dot}</span>`;
  }

  function renderCompositeAvatar(ownerName, fam, size = 36) {
    const ch = esc(avatarChar(ownerName));
    const tone = avatarToneIdx(ownerName);
    const badgeSz = Math.max(15, Math.round(size * 0.48));
    const icoSz = Math.max(10, Math.round(badgeSz * 0.68));
    return `<span class="ava-wrap" style="width:${size}px;height:${size}px">
      <span class="ava ava-round ava-t${tone}" style="width:${size}px;height:${size}px;font-size:${Math.max(12, Math.round(size * 0.39))}px">${ch}</span>
      <span class="ava-badge" style="width:${badgeSz}px;height:${badgeSz}px">${bSvg(fam, icoSz)}</span>
    </span>`;
  }

  function renderGroupMosaic(members, title, size = 34) {
    const list = Array.isArray(members) && members.length ? members.slice(0, 4) : [{ name: title || "室" }];
    if (list.length === 1) {
      return renderHumanAvatar(list[0].name || title || "室", title, size, false);
    }
    const tone = avatarToneIdx(title || list.map((m) => m.name || m.id).join(""));
    const cells = list.map((m) => {
      if (m.type === "agent") {
        return `<span class="mosaic-cell svg">${bSvg(m.id || m.name, Math.max(10, Math.round(size * 0.32)))}</span>`;
      }
      const ch = esc(avatarChar(m.name || m.id));
      const mt = avatarToneIdx(m.name || m.id);
      return `<span class="mosaic-cell ava-t${mt}">${ch}</span>`;
    });
    while (cells.length < 4) {
      cells.push(`<span class="mosaic-cell ava-t${tone}" style="opacity:0.55"></span>`);
    }
    return `<span class="ava-mosaic ava-t${tone}" style="width:${size}px;height:${size}px">${cells.join("")}</span>`;
  }

  function renderQrSvg(text, px = 148) {
    const qrLib = root.XingyuQR || root.QRCode;
    if (!qrLib || typeof qrLib.make !== "function") {
      return `<div class="muted-note">QR 编码模块未加载</div>`;
    }
    try {
      const qr = qrLib.make(String(text || ""));
      const n = qr.size;
      const pad = 2;
      const total = n + pad * 2;
      let rects = "";
      for (let r = 0; r < n; r++) {
        for (let c = 0; c < n; c++) {
          if (qr.modules[r][c]) {
            rects += `<rect x="${c + pad}" y="${r + pad}" width="1" height="1"/>`;
          }
        }
      }
      return `<div class="qr-box"><svg width="${px}" height="${px}" viewBox="0 0 ${total} ${total}" fill="#111111" shape-rendering="crispEdges">${rects}</svg></div>`;
    } catch (e) {
      return `<div class="muted-note">QR 生成失败：${esc(e.message)}</div>`;
    }
  }

  function parseTimeMs(iso) {
    if (!iso) return 0;
    if (typeof iso === "number") return Number.isFinite(iso) ? iso : 0;
    let s = String(iso).trim();
    if (!s) return 0;
    // Normalize PostgreSQL text timestamps like "2026-12-24 02:35:26.78484+00"
    if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}/.test(s)) {
      s = s.replace(" ", "T");
    }
    s = s.replace(/([+-]\d{2})$/, "$1:00");
    if (/[+-]00:00$/.test(s)) s = s.replace(/\+00:00$/, "Z");
    const ms = Date.parse(s);
    return Number.isNaN(ms) ? 0 : ms;
  }

  function fmtTimeShort(iso) {
    if (!iso) return "";
    const ms = parseTimeMs(iso);
    if (!ms) return String(iso).slice(0, 10);
    const d = new Date(ms);
    const now = new Date();
    const sameDay = d.toDateString() === now.toDateString();
    if (sameDay) {
      return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
    }
    return `${d.getMonth() + 1}/${d.getDate()}`;
  }

  function fmtDateTime(iso) {
    if (!iso) return "";
    const ms = parseTimeMs(iso);
    if (!ms) return String(iso);
    const d = new Date(ms);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")} ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  }

  function fmtUptime(secs) {
    const s = Math.max(0, Math.floor(secs || 0));
    if (s < 60) return `${s}s`;
    if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
    return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
  }

  root.XYIcons = {
    BRANDS,
    I,
    CATALOG,
    esc,
    avatarColor,
    orgColor,
    avatarChar,
    resolveCliBrand,
    bSvg,
    setRealModels,
    getModelsForBrand,
    renderHumanAvatar,
    renderCompositeAvatar,
    renderGroupMosaic,
    renderQrSvg,
    parseTimeMs,
    fmtTimeShort,
    fmtDateTime,
    fmtUptime,
  };
})(window);
