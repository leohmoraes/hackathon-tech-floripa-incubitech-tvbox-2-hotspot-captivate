(function () {
  const video = document.getElementById("camera");
  const preview = document.getElementById("preview");
  const canvas = document.getElementById("snap");
  const statusEl = document.getElementById("camera-status");
  const btnCapturar = document.getElementById("btn-capturar");
  const btnRefazer = document.getElementById("btn-refazer");
  const btnFotoNativa = document.getElementById("btn-foto-nativa");
  const frame = document.getElementById("camera-frame");
  const acoes = document.getElementById("camera-actions");
  const fotoInput = document.getElementById("foto");
  const form = document.getElementById("form-registro");

  let stream = null;
  let temSelfie = false;
  let modoFallback = false;

  function maskTel() {
    const tel = document.querySelector('input[name="telefone"]');
    if (!tel) return;
    tel.addEventListener("input", function () {
      let v = tel.value.replace(/\D/g, "").slice(0, 11);
      if (v.length > 6) {
        tel.value = "(" + v.slice(0, 2) + ") " + v.slice(2, 7) + "-" + v.slice(7);
      } else if (v.length > 2) {
        tel.value = "(" + v.slice(0, 2) + ") " + v.slice(2);
      } else {
        tel.value = v;
      }
    });
  }

  function maskCep() {
    const cep = document.querySelector('input[name="cep"]');
    if (!cep) return;
    cep.addEventListener("input", function () {
      let v = cep.value.replace(/\D/g, "").slice(0, 8);
      if (v.length > 5) {
        cep.value = v.slice(0, 5) + "-" + v.slice(5);
      } else {
        cep.value = v;
      }
    });
  }

  function setStatus(msg, isError) {
    if (!statusEl) return;
    statusEl.textContent = msg;
    statusEl.classList.toggle("erro", !!isError);
  }

  function stopCamera() {
    if (!stream) return;
    stream.getTracks().forEach(function (t) {
      t.stop();
    });
    stream = null;
  }

  // Sem contexto seguro (HTTP) o getUserMedia não existe. O input de arquivo com
  // capture abre o app de câmera do próprio celular e funciona em qualquer caso.
  function ativarFallback(msg) {
    modoFallback = true;
    stopCamera();
    if (video) video.classList.add("hidden");
    if (acoes) acoes.classList.add("hidden");
    if (frame && !temSelfie) frame.classList.add("hidden");
    if (fotoInput) {
      fotoInput.accept = "image/*";
      fotoInput.setAttribute("capture", "user");
      fotoInput.removeAttribute("tabindex");
    }
    if (btnFotoNativa) btnFotoNativa.classList.remove("hidden");
    setStatus(msg);
  }

  async function startCamera() {
    if (!video || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      ativarFallback("Toque no botão abaixo para tirar a foto com a câmera do celular.");
      return;
    }

    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: false,
        video: {
          facingMode: { ideal: "user" },
          width: { ideal: 720 },
          height: { ideal: 960 },
        },
      });
      video.srcObject = stream;
      await video.play();
      video.classList.remove("hidden");
      preview.classList.add("hidden");
      btnCapturar.disabled = false;
      btnCapturar.classList.remove("hidden");
      btnRefazer.classList.add("hidden");
      temSelfie = false;
      setStatus("Enquadre o rosto e toque em Tirar selfie.");
    } catch (err) {
      var msg = "Não foi possível abrir a câmera aqui.";
      if (err && (err.name === "NotAllowedError" || err.name === "PermissionDeniedError")) {
        msg = "Permissão da câmera negada no navegador.";
      } else if (err && err.name === "NotFoundError") {
        msg = "Nenhuma câmera encontrada neste aparelho.";
      }
      btnCapturar.disabled = true;
      ativarFallback(msg + " Toque no botão abaixo para usar a câmera do celular.");
    }
  }

  function capturar() {
    if (!video || !canvas || !stream) return;
    var w = video.videoWidth || 640;
    var h = video.videoHeight || 480;
    canvas.width = w;
    canvas.height = h;
    var ctx = canvas.getContext("2d");
    // espelha horizontalmente para bater com o preview (selfie)
    ctx.translate(w, 0);
    ctx.scale(-1, 1);
    ctx.drawImage(video, 0, 0, w, h);

    canvas.toBlob(
      function (blob) {
        if (!blob) {
          setStatus("Falha ao capturar a foto. Tente de novo.", true);
          return;
        }
        var file = new File([blob], "selfie.jpg", { type: "image/jpeg" });
        try {
          var dt = new DataTransfer();
          dt.items.add(file);
          fotoInput.files = dt.files;
        } catch (_) {
          /* alguns browsers antigos — envio via FormData no submit */
          fotoInput._selfieBlob = blob;
        }

        preview.src = URL.createObjectURL(blob);
        preview.classList.remove("hidden");
        video.classList.add("hidden");
        stopCamera();
        temSelfie = true;
        btnCapturar.classList.add("hidden");
        btnRefazer.classList.remove("hidden");
        setStatus("Selfie ok. Pode finalizar o registro.");
      },
      "image/jpeg",
      0.9
    );
  }

  async function refazer() {
    temSelfie = false;
    if (fotoInput) {
      fotoInput.value = "";
      delete fotoInput._selfieBlob;
    }
    if (preview.src) {
      URL.revokeObjectURL(preview.src);
      preview.removeAttribute("src");
    }
    preview.classList.add("hidden");
    setStatus("Abrindo câmera…");
    await startCamera();
  }

  function fotoEscolhida() {
    if (!modoFallback) return;
    var file = fotoInput.files && fotoInput.files[0];
    if (!file) return;
    if (preview.src) URL.revokeObjectURL(preview.src);
    delete fotoInput._selfieBlob;
    preview.src = URL.createObjectURL(file);
    preview.classList.remove("hidden");
    if (frame) frame.classList.remove("hidden");
    temSelfie = true;
    if (btnFotoNativa) btnFotoNativa.textContent = "Tirar de novo";
    setStatus("Foto ok. Pode finalizar o registro.");
  }

  if (btnCapturar) btnCapturar.addEventListener("click", capturar);
  if (btnRefazer) btnRefazer.addEventListener("click", refazer);
  if (fotoInput) fotoInput.addEventListener("change", fotoEscolhida);

  if (form) {
    form.addEventListener("submit", function (e) {
      var temArquivo = fotoInput && fotoInput.files && fotoInput.files.length > 0;
      var temBlob = fotoInput && fotoInput._selfieBlob;
      if (!temSelfie || (!temArquivo && !temBlob)) {
        e.preventDefault();
        setStatus("Tire a selfie antes de finalizar.", true);
        return;
      }
      if (!temArquivo && temBlob) {
        e.preventDefault();
        var fd = new FormData(form);
        fd.set("foto", fotoInput._selfieBlob, "selfie.jpg");
        var btn = document.getElementById("btn-enviar");
        if (btn) {
          btn.disabled = true;
          btn.textContent = "Enviando…";
        }
        fetch(form.action, { method: "POST", body: fd, credentials: "same-origin" })
          .then(function (res) {
            return res.text().then(function (html) {
              document.open();
              document.write(html);
              document.close();
            });
          })
          .catch(function () {
            setStatus("Falha ao enviar. Verifique a rede e tente de novo.", true);
            if (btn) {
              btn.disabled = false;
              btn.textContent = "Finalizar registro";
            }
          });
      }
    });
  }

  maskTel();
  maskCep();
  startCamera();
})();
