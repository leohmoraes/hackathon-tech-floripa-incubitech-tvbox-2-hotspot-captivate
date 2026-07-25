(function () {
  const totalEl = document.getElementById("total");
  const listaEl = document.getElementById("lista");
  let lastKey = "";

  async function atualizar() {
    try {
      const res = await fetch("/api/monitor", { cache: "no-store" });
      if (!res.ok) return;
      const data = await res.json();
      totalEl.textContent = String(data.total ?? 0);

      const lista = data.lista || [];
      const key = data.total + "|" + lista.map(function (i) {
        return (i.nome || "") + (i.medico || "") + (i.horario || "");
      }).join(";");
      if (key === lastKey) return;
      lastKey = key;

      listaEl.innerHTML = "";
      lista.slice().reverse().forEach(function (item) {
        const li = document.createElement("li");
        li.className = "monitor-item";

        const nome = document.createElement("span");
        nome.className = "m-nome";
        nome.textContent = item.nome || "—";

        const medico = document.createElement("span");
        medico.className = "m-medico";
        medico.textContent = item.medico || "—";

        const hora = document.createElement("span");
        hora.className = "hora";
        hora.textContent = item.horario || "";

        li.appendChild(nome);
        li.appendChild(medico);
        li.appendChild(hora);
        listaEl.appendChild(li);
      });
    } catch (_) {
      /* silencioso */
    }
  }

  atualizar();
  setInterval(atualizar, 3000);
})();
