# Agendamento — TV Box Armbian (linux/arm64)

Servidor Go + SQLite para registrar os agendamentos do dia (nome, telefone, CEP, médico e selfie).
Pensado para rodar **na própria TV Box** (Armbian aarch64): a TV exibe o QR Code e a fila ao vivo, e os
pacientes preenchem o formulário pelo celular, na mesma rede Wi-Fi.

O binário é autocontido e não usa CGO — o SQLite é o `modernc.org/sqlite`, escrito em Go puro —, então o
cross-compile a partir do Windows ou de qualquer Linux funciona sem toolchain ARM.

## Como funciona

O mesmo conjunto de rotas é servido em duas portas ao mesmo tempo:

- **HTTP na porta 8080** — usada pela TV e pela área administrativa. Sem HTTPS aqui, para não exibir o
  aviso de certificado autoassinado na tela do salão.
- **HTTPS na porta 8443** — usada pelo formulário no celular. É obrigatório, porque os navegadores só
  liberam o acesso à câmera (`getUserMedia`) em contexto seguro.

Na primeira execução o servidor gera um certificado ECDSA autoassinado em `data/certs/`, incluindo o IP da
LAN detectado como SAN. O IP é descoberto no boot, ignorando loopback, interfaces de container e endereços
de link-local.

## Rotas

| Rota | Função |
|------|--------|
| `/` | Painel da TV: link do formulário e monitor ao vivo (total e nomes mascarados) |
| `/qrcode` | Tela cheia com o QR Code do formulário |
| `/qrcode.png` | Imagem PNG do QR Code |
| `/formulario` | Formulário do paciente (HTTPS, 1 registro por aparelho/dia) |
| `/registrar` | Recebe o POST do formulário |
| `/api/monitor` | JSON consumido pelo painel da TV |
| `/adm` | Área administrativa: lista completa do dia e cadastro de médicos |
| `/adm/medicos` | Adiciona, desativa e reativa médicos |
| `/adm/sair` | Encerra a sessão administrativa |
| `/uploads/` | Selfies exibidas na área administrativa (exige sessão, sem listagem do diretório) |

## Requisitos

- **Go 1.22+** na máquina que compila (não é necessário na TV Box).
- TV Box com Armbian **aarch64** e acesso SSH.
- Celulares e TV na **mesma rede local**.

## 1. Compilar o pacote

No Windows, dentro da pasta `agendamento`:

```powershell
.\build-arm64.ps1
```

No Linux ou macOS:

```bash
./build-arm64.sh
```

Os dois geram `dist/linux-arm64/` com o pacote completo:

- `agendamento` — binário linux/arm64 (`CGO_ENABLED=0`)
- `web/` — templates e arquivos estáticos
- `agendamento.service` — unidade systemd
- `instalar.sh` — instalador

O script PowerShell ainda converte o `instalar.sh` para quebras de linha LF, já que o shell do Armbian não
executa script salvo com CRLF.

## 2. Instalar na TV Box

```bash
# no PC
scp -r dist/linux-arm64 usuario@IP-DA-TVBOX:/tmp/agendamento

# na TV Box
ssh usuario@IP-DA-TVBOX
sudo bash /tmp/agendamento/instalar.sh
```

O instalador cria o usuário de sistema `agendamento` (sem shell), publica os arquivos em `/opt/agendamento`,
habilita o serviço no boot e libera as portas 8080 e 8443 no `ufw`, caso ele esteja ativo.

```bash
sudo systemctl status agendamento
sudo journalctl -u agendamento -f
```

## 3. Definir a senha administrativa

Não existe senha padrão. No **primeiro acesso** a `http://IP-DA-TVBOX:8080/adm`, a tela pede que você defina
a senha (mínimo de 6 caracteres, com confirmação). Ela é hasheada com **bcrypt** e gravada na tabela `auth`
do SQLite; nos acessos seguintes a mesma tela passa a pedir apenas o login.

A sessão administrativa dura 12 horas e usa o cookie `adm_auth`, que guarda um token aleatório validado
pelo servidor. As sessões ficam em memória: reiniciar o serviço ou redefinir a senha exige novo login.

Para redefinir a senha, apague o registro e acesse `/adm` novamente:

```bash
sudo apt install sqlite3          # se ainda não estiver instalado
sudo -u agendamento sqlite3 /opt/agendamento/data/agendamentos.db "DELETE FROM auth;"
```

## 4. Cadastrar os médicos

**Esse passo é obrigatório antes de abrir o formulário aos pacientes.** O campo "Médico" só aceita um nome
que exista e esteja ativo no cadastro; enquanto a lista estiver vazia, o botão de envio do formulário fica
desabilitado.

Em `/adm`, use o painel "Médicos" para adicionar os nomes. Médicos podem ser desativados e reativados sem
perder o histórico dos agendamentos já registrados.

## 5. Abrir o painel na TV

Abra `http://IP-DA-TVBOX:8080` no navegador da TV, em tela cheia. O painel mostra o QR Code, o total do dia
e a fila com os nomes mascarados (apenas a inicial de cada palavra), e se atualiza sozinho.

Ao ler o QR Code, o celular abre `https://IP-DA-TVBOX:8443/formulario` e vai exibir um **aviso de certificado
não confiável** — é o certificado autoassinado. O paciente precisa aceitar o aviso ("Avançado" → "Continuar")
para que a câmera funcione. Vale orientar as funcionárias sobre isso.

O endereço divulgado no botão e no QR vem do IP detectado no boot. Quando a TV Box tem mais de uma interface
— o caso do hotspot, com a Ethernet de administração ao lado da Wi-Fi do AP —, defina `PUBLIC_HTTPS_URL` para
fixar o endereço que os celulares realmente alcançam. Quem abrir `/formulario` em HTTP (link antigo, portal
cativo na porta 80 ou acesso direto à 8080) é redirecionado para essa URL, a menos que `FORCE_HTTPS_FORM`
esteja desligado.

Se mesmo assim a câmera embutida não abrir — HTTP sem contexto seguro, permissão negada ou navegador antigo —,
o formulário troca o preview ao vivo por um botão que abre o **app de câmera do próprio celular**. Esse caminho
não exige HTTPS, então o registro continua possível em qualquer cenário.

## Desenvolvimento local

```bash
go run .
```

No Windows há também o `rodar.bat`, que localiza o Go e sobe o servidor. Em execução local os caminhos são
resolvidos a partir do diretório atual; em produção, a partir da pasta do binário.

## Variáveis de ambiente

| Variável | Padrão | Descrição |
|----------|--------|-----------|
| `PORT` | `8080` | Porta HTTP, escutando em `0.0.0.0` |
| `TLS_PORT` | `8443` | Porta HTTPS do formulário |
| `PUBLIC_HTTPS_URL` | vazio | Endereço fixo do formulário no botão e no QR, ex.: `https://192.168.4.1`. Vazio = IP detectado + `TLS_PORT` |
| `FORCE_HTTPS_FORM` | `true` | `/formulario` aberto em HTTP responde 302 para o endereço HTTPS |
| `APP_DIR` | pasta do binário | Raiz de `web/`, `data/` e `uploads/` |
| `DB_PATH` | `data/agendamentos.db` | Arquivo SQLite |
| `UPLOADS_DIR` | `uploads` | Selfies enviadas |
| `CERTS_DIR` | `data/certs` | `cert.pem` e `key.pem` autoassinados |

Caminhos relativos são resolvidos a partir de `APP_DIR`. Os valores usados em produção ficam na unidade
systemd, em `/etc/systemd/system/agendamento.service`; depois de editá-la:

```bash
sudo systemctl daemon-reload
sudo systemctl restart agendamento
```

## Dados

Três tabelas no SQLite, criadas automaticamente na primeira execução:

| Tabela | Conteúdo |
|--------|----------|
| `agendamentos` | Registros do dia, com o dia em coluna própria e índices únicos por `(telefone, dia)` e `(device_id, dia)` |
| `medicos` | Nomes exibidos no formulário, com flag de ativo |
| `auth` | Linha única (`id = 1`) com o hash bcrypt da senha administrativa |

Telefone e CEP são normalizados para apenas dígitos antes de gravar, de modo que diferenças de formatação
não driblem a checagem de duplicidade.

Para backup, copie o banco e as fotos:

```bash
sudo tar czf agendamento-backup.tar.gz -C /opt/agendamento data uploads
```

## Regras de negócio

- Só os dados do **dia corrente** aparecem no painel e na área administrativa.
- Um registro por aparelho e por telefone a cada dia, garantido pelos índices únicos e pelo cookie
  `agendamento_token` (válido por 7 dias).
- Não há edição de registros.
- Selfie obrigatória, aceita em JPG, PNG ou WebP. Se a gravação no banco falhar, o arquivo é removido do
  disco para não deixar foto órfã.
- O médico informado precisa estar ativo no cadastro.

## Solução de problemas

| Sintoma | O que verificar |
|---------|-----------------|
| A página não abre de outro aparelho | Firewall: `sudo ufw allow 8080/tcp` e `sudo ufw allow 8443/tcp` |
| A câmera não abre no celular | O acesso precisa ser por HTTPS na porta 8443, e o aviso de certificado precisa ter sido aceito. Sem isso o formulário oferece o botão da câmera nativa |
| O QR Code aponta para `localhost` | O servidor não detectou o IP da LAN; confirme que a interface de rede está ativa e reinicie o serviço |
| O QR Code aponta para o IP errado (várias interfaces) | Defina `PUBLIC_HTTPS_URL` com o endereço alcançável pelos celulares |
| "Nenhum médico cadastrado" no formulário | Cadastre ao menos um médico em `/adm` |
| Certificado com IP antigo após trocar de rede | Apague `data/certs/` e reinicie o serviço para gerar um novo |
| O serviço não sobe | `sudo journalctl -u agendamento -n 50` |

## Notas sobre a TV Box

- Arquitetura esperada: `uname -m` deve retornar `aarch64`.
- A unidade limita a memória em `MemoryMax=256M` e reinicia sempre em caso de falha (`Restart=always`),
  o que é adequado ao hardware modesto do aparelho.
- O serviço roda como usuário sem privilégios, com `WorkingDirectory=/opt/agendamento`.
