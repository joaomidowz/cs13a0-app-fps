<p align="center">
  <img src="docs/icon.png" width="96" alt="">
</p>

<h1 align="center">CS13A0 Client</h1>

<p align="center">
  Mais FPS no CS2 sem trocar de PC. Um <code>.exe</code> só, sem instalar e sem mexer no jogo.
</p>

<p align="center">
  <a href="https://github.com/joaomidowz/cs13a0-app-fps/releases/latest/download/CS13A0-Client.exe"><b>⬇ Baixar para Windows</b></a>
  &nbsp;·&nbsp;
  <a href="https://github.com/joaomidowz/cs13a0-app-fps/releases">Todas as versões</a>
</p>

![Tela do CS13A0 Client](docs/screenshot.png)
<sub>Captura com números de exemplo. O seu resultado depende do seu PC.</sub>

## O que ele faz

**FPS+**: liga ajustes no Windows e no CS2, abre o jogo pela Steam e desfaz tudo quando o CS2 fecha.

- Plano de energia "Desempenho Máximo"
- Gravação em segundo plano do Xbox Game Bar desligada e Modo de Jogo ligado
- GPU dedicada para o CS2 (faz diferença em notebook com duas placas de vídeo)
- CS2 em prioridade alta
- FPS sem limite (`fps_max 0`)
- Vídeo competitivo, opcional: sombras e efeitos no mínimo, sombras dinâmicas em "Todas"

Dá para escolher um perfil pronto (Equilibrado, Desempenho, Competitivo) ou ligar ajuste por ajuste, em dois modos:

- **Abrir pelo app**: o app abre o CS2 com o boost e desfaz tudo quando o jogo fecha.
- **Sempre ativo** (para FACEIT, GC e Steam): liga uma vez e os ajustes ficam até você desligar. Abra o CS2 por onde quiser; não precisa deixar o app aberto.

**Benchmark**: mede de verdade quanto os ajustes rendem no seu PC. O app roda o mapa [CS2 FPS BENCHMARK DUST2](https://steamcommunity.com/sharedfiles/filedetails/?id=3240880604) em 3 cenários (do jeito que está, com o boost, e com o boost + vídeo competitivo) e compara a média de FPS e o 1% low. Ele abre o CS2, entra no mapa e fecha o jogo sozinho. O relatório fica em `Documentos\CS13A0 Client`.

**Estudo de demo**: abra uma demo (.dem, .dem.zst ou .dem.gz) e veja, tick a tick, as teclas de qualquer jogador (W, A, S, D, Walk, Duck, Jump e os botões do mouse), a velocidade e se a arma estava precisa em cada tiro, como nos vídeos de análise de movimentação. Cada granada da demo vira um comando `setpos`/`setang` para treinar no mapa, e as que você salvar ficam na **Biblioteca**, por mapa. Ler a demo não toca no jogo.

**Em breve**: PRO Config (mira, sensibilidade e vídeo dos pros) e Clips (replay instantâneo e corte automático de jogadas).

## Como usar

1. Baixe o [CS13A0-Client.exe](https://github.com/joaomidowz/cs13a0-app-fps/releases/latest/download/CS13A0-Client.exe) e dê dois cliques.
2. Na primeira vez o Windows pode mostrar um aviso azul, porque o `.exe` não tem assinatura digital paga. Clique em **Mais informações** e depois em **Executar assim mesmo**.
3. Para jogar com boost: feche o CS2, escolha os ajustes na tela **FPS+** e clique em **Jogar CS2 com boost**. Deixe o app aberto enquanto joga; quando o CS2 fechar, tudo volta ao normal.
4. Para o benchmark: inscreva-se no mapa de benchmark na Oficina, abra o CS2 uma vez para ele baixar e feche. Depois vá em **Benchmark** e clique em **Rodar benchmark**. Não mexa no PC até acabar (uns 3 minutos por teste).

## Estudar as suas demos

### 1. Pegar a sua demo
- **Partida oficial (Premier ou Competitivo):** no CS2, **Assistir → Suas partidas**, escolha a partida e clique em **Baixar**. O arquivo vai para `...\Steam\steamapps\common\Counter-Strike Global Offensive\game\csgo\replays`.
- **FACEIT ou GC:** na página da partida, clique em **Baixar demo**. Se vier `.rar` ou `.zip`, extraia o `.dem` antes; `.dem.zst` e `.dem.gz` o app abre direto.

### 2. Abrir no app
1. Aba **Estudo de demo → Abrir demo** (a janela já abre na pasta `replays`).
2. Na lista de **jogadores**, escolha você; do lado do nome aparece a sua % de tiros precisos.
3. Escolha o **round**.

### 3. Achar os erros
- **Tiros andando:** na lista **Tiros**, os vermelhos ("andando" ou "no ar") saíram com a arma imprecisa. Clique em um para ir direto ao momento.
- **Counter-strafe:** perto do tiro, use ◀ e ▶ (tick a tick). O certo é a tecla oposta acender (andando com D, aperta A) e a velocidade cair abaixo da linha "limite" antes do clique.
- **Gráfico:** verde = parado (preciso), laranja = andando (impreciso), vermelho = no ar. Pontos vermelhos são tiros perdidos por movimento.
- **Compare com um pro:** abra uma demo de pro na mesma situação e veja como ele para antes de atirar.

### 4. Ver o lance no CS2, lado a lado
1. No CS2: **Assistir → Suas partidas → Assistir**, ou no console `playdemo replays/nome-do-arquivo`.
2. `Shift + F2` abre os controles: vá ao mesmo round e pause no lance.
3. No app, mesmo round, clique no mesmo tiro. O CS2 mostra a tela; o app mostra as mãos.

### 5. Treinar as granadas
1. Em **Granadas da demo**, clique em **Copiar** (ou **Salvar** para guardar na Biblioteca).
2. No CS2, no console: `map de_mirage` (o mapa da demo) e depois `sv_cheats 1`.
3. Cole o comando no console: você vai para o lugar exato, mirando no ponto exato. Repita a técnica do card (pulo, correndo, clique direito).

## É seguro para o VAC?

O app não injeta nada no CS2, não lê e não altera a memória do jogo. Ele só usa recursos oficiais:

- opções de inicialização da Steam (`+fps_max`; no benchmark offline também `-condebug` e `-netconport`);
- configurações do Windows da sua própria conta (não pede administrador);
- o arquivo de vídeo do CS2 (`cs2_video.txt`), com backup antes de qualquer mudança.

## FACEIT e Gamers Club

Use o modo **Sempre ativo**. Nele o app não toca no jogo: nada de prioridade alta, nada de opções de inicialização e nenhum acesso ao processo do CS2. Ficam só as configurações do Windows da sua conta (plano de energia, Game Bar, GPU preferida) e o arquivo de vídeo do CS2, que o próprio jogo grava. Ligue o modo com o CS2 fechado e depois abra o anti-cheat e o jogo normalmente.

Não rode o **benchmark** com o anti-cheat da FACEIT ou da GC aberto: ele é offline e usa a porta de console do jogo.

## O que muda no PC e como volta

| Ajuste | Onde | Como volta |
|---|---|---|
| Plano de energia | `powercfg` | volta para o plano que você usava |
| Game Bar e Modo de Jogo | registro da sua conta (`HKCU`) | valores originais restaurados |
| GPU dedicada | `HKCU\Software\Microsoft\DirectX\UserGpuPreferences` | valor original restaurado |
| Prioridade alta | processo do CS2 | some quando o jogo fecha |
| FPS sem limite | opção `+fps_max 0` | vale só para aquela abertura |
| Vídeo competitivo | `cs2_video.txt` | volta para as suas opções; o que você mudar no menu do jogo durante a partida fica como você deixou |

O estado original é salvo em `%LOCALAPPDATA%\CS13A0Client\state.json` **antes** de qualquer mudança. Se o PC travar ou o app for fechado à força, ele desfaz tudo na próxima vez que abrir.

A única coisa que fica: depois do primeiro uso, o plano "Desempenho Máximo" passa a aparecer na lista de planos de energia do Windows.

## Problemas comuns

- **O app pede o WebView2.** O app usa o WebView2 da Microsoft para desenhar a janela. O Windows 11 já tem; no Windows 10, aceite abrir a página de download que o app sugere.
- **O Windows perguntou sobre o firewall do CS2.** No benchmark, o app conversa com o console do jogo por uma porta local do próprio PC (`127.0.0.1`). Pode permitir em rede privada.
- **O benchmark não trouxe a média.** Na tela do benchmark, clique em **Diagnóstico** e mande os arquivos `app.log` e `ultimo-console.log` numa [issue](https://github.com/joaomidowz/cs13a0-app-fps/issues).

## Para quem quer compilar

Precisa do Go 1.27+ e do `rsrc` (`go install github.com/akavel/rsrc@v0.10.2`). Funciona em Windows (Git Bash), Linux e macOS:

```bash
./build.sh
```

O `.exe` sai em `dist/`. A interface fica em `ui/index.html`; aberta direto no navegador, ela roda numa simulação (acrescente `#demo` no endereço para ver um resultado de exemplo).

Para publicar uma versão nova, atualize `docs/release-notes.md` e crie uma tag. O GitHub Actions testa, compila e publica o `.exe` na página de Releases:

```bash
git tag v0.3.0
git push origin v0.3.0
```

## Créditos

- Leitura das demos com [demoinfocs-golang](https://github.com/markus-wa/demoinfocs-golang); decodificação das teclas portada do [demoparser](https://github.com/LaihoE/demoparser) (MIT).
- Mapa [CS2 FPS BENCHMARK DUST2](https://steamcommunity.com/sharedfiles/filedetails/?id=3240880604), da Oficina da Steam.
- [go-webview2](https://github.com/jchv/go-webview2), [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) e [rsrc](https://github.com/akavel/rsrc).
- Identidade visual do cs13a0.
