// Envia a hora do aparelho para o servidor corrigir o relógio quando a TV Box
// está sem RTC/NTP. O servidor só aceita ajuste forward-only e dentro de uma
// janela plausível, então isto é seguro rodar em qualquer página do portal.
(function () {
  try {
    fetch("/api/hora", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ epochMs: Date.now() }),
      keepalive: true,
    }).catch(function () {});
  } catch (_) {}
})();
