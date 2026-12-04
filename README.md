# SENTINELLA RTC

Viewer de câmeras Xiongmai/DVRIP para Windows x64 e Linux ARMv7, com vídeo e áudio originais, sem transcodificação. O servidor repassa os streams; o navegador decodifica e apresenta o mosaico.

**Versão 0.6.3.** Fontes e pacotes para Windows x64 e Linux ARMv7 estão em [Releases](https://github.com/oppalla/sentinella-rtc/releases/tag/v0.6.3). A publicação foi autorizada após revisão de privacidade; nenhum dado de uma instalação pessoal foi confirmado no escopo revisado. Consulte o [resumo e seus limites](docs/PRIVACY-REVIEW.md). A revisão não certifica a segurança completa do software nem a compatibilidade com todos os dispositivos.

## Recursos

- Cinco feeds, perfis principal/Leve, layouts por navegador, arraste magnético e redimensionamento com proporção original.
- Áudio, microfone, PTZ, favoritos armazenados na câmera, FPS, foto e picture-in-picture, conforme suporte do navegador e do firmware.
- HTTPS, senha própria do site e sessões que revogam também a mídia.
- Cofre DPAPI no Windows; envelope AES-256-GCM e credencial systemd no Linux.
- Integração Linux com proteção de recursos, prontidão e recuperação separadas do gravador.

Esta base requer **exatamente cinco câmeras**. Os exemplos CAM01–CAM05 são fictícios; IPs, contas e senhas devem ser informados por cada instalação. Nenhuma credencial ou endereço de implantação acompanha o repositório. HEVC e microfone dependem do cliente e da confiança no certificado local.

## Compilação

Requisitos de desenvolvimento: Go **1.27.2** e Node **24 ou posterior**. Dependências são fixadas nos go.mod/go.sum. Com Go no PATH:

```sh
node tools/build.cjs --test
node tools/test-engine.cjs
```

Para SDK/cache explícitos, use `--go <EXECUTAVEL_GO> --module-cache <CACHE_MODULOS> --build-cache <CACHE_BUILD>`. `--offline` impede downloads de módulos. O primeiro build com cache vazio requer acesso ao proxy oficial Go. Saídas ficam em out e não devem ser versionadas. Veja [BUILD.md](docs/BUILD.md).

## Uso

No pacote Windows gerado: configurar.cmd cadastra as cinco câmeras por prompts; abrir-viewer.cmd inicia o servidor. O padrão é loopback e o estado fica no perfil privado da conta Windows. Veja [WINDOWS.md](docs/WINDOWS.md).

No Linux: revise [platform/armbian/README.md](platform/armbian/README.md), renderize as unidades antes de instalar e forneça seus próprios caminhos, contas, rede e inventário. O modo integrado depende de um gravador/relay existente em loopback8554 e aliases iguais aos IDs cadastrados. O instalador não instala firmware, formata mídias, altera encoders ou cria o gravador.

## Auditoria e contribuição

```sh
node tools/audit.cjs --self-test
node tools/audit.cjs
node tools/privacy-check.cjs
```

A auditoria automática é heurística e complementa a revisão dos arquivos, das exceções e de todo o histórico Git. O procedimento para repetir a revisão está em [AUDITOR-PROMPT.md](docs/AUDITOR-PROMPT.md) e o resultado inicial em [PRIVACY-REVIEW.md](docs/PRIVACY-REVIEW.md). Alterações posteriores precisam de nova verificação. Não envie perfis de navegador, imagens, vídeos, capturas, estado privado, logs de execução ou configuração real em issues, commits ou artefatos.

O nome SENTINELLA RTC e os identificadores genéricos do software são mantidos. Domínios pessoais, apelidos reais de câmeras, procedência de instalações e medições operacionais não fazem parte desta árvore. Licenças e atribuições dos autores upstream são preservadas em LICENSE e licenses.

Licença MIT para o código próprio. O motor go2rtc e as dependências mantêm suas licenças e avisos. Código e scripts são candidatos para revisão; resultados sintéticos não certificam todos os firmwares, reboot de uma instalação ou capacidade prolongada em qualquer hardware.
