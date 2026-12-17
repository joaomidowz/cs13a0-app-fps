## Como instalar

1. Baixe o **CS13A0-Client.exe** aqui embaixo, em *Assets*.
2. Dê dois cliques. Não precisa instalar nem ser administrador.
3. Na primeira vez o Windows pode mostrar um aviso azul (o `.exe` não tem assinatura digital paga): clique em **Mais informações** e depois em **Executar assim mesmo**.

Para o benchmark, inscreva-se antes no mapa [CS2 FPS BENCHMARK DUST2](https://steamcommunity.com/sharedfiles/filedetails/?id=3240880604) e abra o CS2 uma vez para ele baixar.

## Novidades da v0.4.0

- **Estudo de demo** (aba nova): abra uma demo (.dem, .dem.zst, .dem.gz) e veja, tick a tick, as teclas de qualquer jogador (W, A, S, D, Walk, Duck, Jump, M1, M2), a velocidade e se a arma estava precisa em cada tiro. Gráfico do round com os tiros marcados, controles de ±2/5/10 s, tick a tick, ¼×, ½× e 1×, e as setas do teclado.
- **Granadas da demo**: cada granada com tipo, round e como foi jogada (pulo, correndo, andando, agachado, clique direito), e o comando `setpos`/`setang` para treinar no mapa. Botão **Copiar posição** para qualquer momento da demo.
- **Biblioteca**: salve as granadas que quiser treinar; ficam separadas por mapa.

## Novidades da v0.3.1

- Benchmark: tira a tentativa com `-insecure`, porque nesse modo o CS2 não abre mapas da Oficina. Se o console do CS2 não abrir, os próximos testes vão direto para o modo manual.

## Novidades da v0.3.0

- **Modo Sempre ativo** (tela FPS+): liga os ajustes uma vez e eles valem para o CS2 aberto por qualquer lugar (Steam, FACEIT, GC), até você desligar. Não precisa deixar o app aberto. Neste modo o app não toca no jogo: sem prioridade alta e sem opções de inicialização, só configurações do Windows da sua conta e o arquivo de vídeo.
- Benchmark: se o CS2 não abrir a porta do console, o app reabre o jogo em modo offline (`-insecure`, só no mapa de benchmark) e lembra o que funcionou no seu PC. Se nem assim abrir, os próximos testes vão direto para o modo manual, sem esperar.

## Novidades da v0.2.2

- Corrige "O app não conseguiu falar com o console do CS2": a engine abre o console no IP de rede do PC, não só em 127.0.0.1. Agora o app pergunta ao Windows onde o CS2 está escutando e conecta lá (e também tenta os IPs das placas de rede).
- O app.log registra as portas que o CS2 abriu e em qual endereço o app conectou.

## Novidades da v0.2.1

- Corrige o benchmark parado em "Esperando o CS2 abrir…": o console do CS2 agora usa uma porta baixa (2121), como os outros programas que conversam com o jogo.
- O app confere com que opções o CS2 abriu. Se a Steam não repassar as opções do app, ele reabre o jogo direto pelo executável, já com elas.
- O app.log registra com que opções o CS2 abriu, para facilitar o diagnóstico.

## Novidades da v0.2.0

- O benchmark entra no mapa sozinho: o app conversa com o console do CS2 por uma porta local (`-netconport`), sem simular teclado.
- A média e o 1% low chegam direto pelo console, sem depender de arquivo de log.
- Botão **Diagnóstico** na tela do benchmark, para mandar os detalhes quando algo falhar.
