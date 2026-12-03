# Build, testes e pacotes

Go1.27.2 e Node24 são dependências declaradas de desenvolvimento. SDK e cache de módulos pertencem ao desenvolvedor, sem caminhos pessoais obrigatórios. Os módulos são fixados por go.mod/go.sum; o build recusa outra versão de Go.

```sh
node tools/build.cjs --test
node tools/test-engine.cjs
node tools/audit.cjs --self-test
node tools/audit.cjs
node tools/privacy-check.cjs
```

Alvos: `--target windows`, `linux-armv7`, `fixture` ou all. A fixture é um gateway do port compilado para testes Windows. A execução dos testes Windows exige hostWindows; em outro host são marcados como não executados. Cross-compilar ELFARM não é executar testes no ARM. `--go`, `--module-cache`, `--build-cache`, `--offline` e `--out` permitem declarar as entradas e saídas explicitamente.

O build verifica referências de software em references.json. A remoção de links externos da identidade visual muda os hashes dos gateways; esta árvore tem referências próprias. O motor e o gateway têm ciclos separados. Não reutilize relatórios de uma versão anterior como se tivessem validado o commit atual.

O teste focado do motor usa somente fixtures públicas. Três replays privados opcionais ficam skipped, e uma suíte upstream que depende de testify é omitida por overlay; os testes próprios DVRIP e de revogação WebRTC continuam. Isso não equivale a toda a suíte upstream.

Para testes de navegador, informe executáveis próprios em SENTINELLA_BROWSER e SENTINELLA_FFMPEG. Eles geram mídia e segredos descartáveis somente em loopback, sem usar dispositivos reais:

```sh
node tests/browser-windows.cjs
node tests/browser-port.cjs
node tests/relay.cjs
```

Execute sequencialmente. O relay fictício exige loopback8554 livre e recusa colisão sem parar outros processos. O navegador usa perfil descartável e microfone virtual. Saídas em out/test-output são privadas e ficam fora do Git, inclusive screenshots sintéticos e dumps. O servidor em produção não precisa de FFmpeg, Go ou Node.

Os testes de integração systemd são locais e simulam kernel e systemctl:

```sh
cd platform/armbian
python3 -m unittest -v test_local.py
```

Python3.10 ou posterior é necessário para essa integração. Os testes não instalam serviços nem acionam um gravador real. Uma instalação de destino, credencialsystemd ou boot não são condições para auditar o conteúdo deste repositório.

Após revisar docs/VALIDATION.json, o empacotador gera três ZIPs com hashes por arquivo:

```sh
node tools/package.cjs
node tools/verify.cjs out/releases/<PACOTE.zip>
```

O empacotamento não publica releases nem faz push. Não anexar binários ou ZIPs gerados antes de a revisão de privacidade verificar também esses artefatos. Este repositório começa com fontes, ferramentas e exemplos apenas. O procedimento opcional de NTP local não aplica configuração no sistema.
