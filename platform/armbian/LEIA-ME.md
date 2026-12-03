# Instalação do Sentinella RTC em Linux ARMv7

Integração systemd para uma instalação própria, com conta dedicada, credencial criptografada e proteção do gravador.

## Dependências e contrato do gravador

Requer Linux ARMv7/armhf, Python 3.10 ou posterior, systemd com cgroup v2, `systemd-run`, `systemd-creds`, utilitários de contas e `/run` em tmpfs. Binários Go estáticos dispensam SDK no dispositivo. A verificação exige a CA pública do gateway conferida pelo operador.

O gateway atual exige exatamente cinco câmeras e consome os streams principais em `rtsp://127.0.0.1:8554/ID`. Cada `id` no inventário deve corresponder ao alias do relay local, com vídeo e áudio. IDs começam por letra maiúscula e usam até 32 caracteres entre letras maiúsculas, números e sublinhado, sem sufixo `_SUB`. Esse endpoint é fixo nesta versão. Os streams leves e comandos de câmera usam as credenciais locais cadastradas no setup. O gravador e o relay são dependências externas a esta integração.

O exemplo usa endereços TEST-NET. Edite `config.example.json` e salve como `config.local.json`, com endereço local real, CIDR, contas, caminhos e inventário. As duas contas devem ser distintas e possuir grupos homônimos. A conta do gravador e sua unidade precisam existir. A instalação cria a conta dedicada do viewer se necessário e exige shell sem login. Os caminhos de estado do NVR devem ser legíveis pela sua própria conta.

| Campo | Uso |
| --- | --- |
| `unit_base` | Prefixo próprio das unidades, iniciado por `sentinella-` |
| `prefix` | Releases e link `current`, filho direto de `/opt` |
| `helpers` | Helpers e `runtime.json`, filho direto de `/usr/local/libexec` |
| `state` | Cofre e TLS privados do viewer, filho direto de `/var/lib` |
| `guard_state` | Logs privados da guarda, filho direto de `/var/lib` |
| `credential` | Envelope systemd em `/etc/credstore.encrypted/UNIT_BASE.key` |
| `nvr_user`, `nvr_unit` | Identidade e unidade do gravador existente |
| `nvr_state`, `nvr_heartbeat` | Estado principal e progresso independente, em caminhos fora de `/home` |
| `listen`, `media_port`, `lan_cidr` | Endereço HTTPS, porta de mídia e rede permitida |
| `thermal_path` | Sensor Linux em milésimos de grau Celsius |
| `cameras` | Inventário público com aliases, nomes, IPs, portas e opção prelogin |

O parâmetro `prelogin` segue a compatibilidade DVRIP de cada câmera. O setup pede usuários e senhas em entrada oculta. Esses valores entram no gateway por stdin e são guardados no cofre criptografado.

## Renderização e instalação

Os comandos abaixo são executados no diretório deste componente. A pasta `binaries` pode ser substituída por `out/linux-armv7` da árvore de compilação.

```sh
python3 gerenciar.py render --config config.local.json --output unidades-revisao
sudo python3 gerenciar.py install --config config.local.json \
  --gateway binaries/sentinella-rtc --gateway-sha256 HASH_DO_MANIFESTO \
  --engine binaries/go2rtc-viewer-armv7 --engine-sha256 HASH_DO_MANIFESTO \
  --release 0.6.3-audit.1
sudo python3 gerenciar.py setup --config config.local.json
sudo python3 gerenciar.py start --config config.local.json
```

`render` só cria arquivos no diretório indicado e permite revisar unidades e configuração. `install` valida hashes e ELF32 ARM, prepara diretórios, conta, credencial criptografada e integração systemd. Arquivos existentes divergentes são preservados e exigem revisão. Repetir a mesma instalação permite retomar uma etapa parcial com os mesmos artefatos. Upgrade para um release diferente exige plano específico e preservação do estado.

`setup` exige terminal interativo. O helper de credencial recebe a chave via systemd, cria uma cópia privada em tmpfs e executa o gateway. O cofre existente causa recusa para evitar redefinição de acesso. `start` habilita e inicia o viewer e o timer de recuperação. Os limites do exemplo sao valores iniciais. Ajuste CPU e memoria conforme os recursos disponiveis no ambiente de destino.

## Estado do NVR e progresso independente

O estado principal deve ser JSON com `time` ISO8601 e `session` não vazia. A guarda também registra `cameras`, quando disponível, com os campos de progresso do contrato original. A idade do estado é avaliada junto aos processos do cgroup da unidade NVR.

O heartbeat opcional usa o seguinte formato. `age` é a idade em segundos do último avanço real do capturador, medida com relógio monotônico. O produtor só inclui capturadores vivos que já receberam quadros.

```json
{
  "time": "2000-01-01T00:00:00+00:00",
  "supervisor": 1000,
  "recorders": [{"pid": 1001, "age": 1.5}]
}
```

O supervisor e os capturadores devem pertencer ao cgroup atual do NVR. A guarda aceita heartbeat com até 15 segundos de idade e avanço acumulado de até 30 segundos. Isso evita paradas por atrasos do estado principal enquanto a captura continua. Cada câmera indisponível é tolerada individualmente.

`integracao_nvr/progresso_nvr.py` é um produtor opcional para integração explícita pelo mantenedor do gravador. Deve receber um callback rápido que consulte progresso real em memória e executar numa thread independente da publicação e retenção. A pasta do heartbeat deve ser privada do gravador e ficar em armazenamento do sistema. Sua adoção requer alteração e validação próprias do NVR. A instalação do viewer consome o arquivo quando ele já existe. Sem heartbeat, usa a verificação do estado principal recente.

## Proteção e recuperação

As unidades usam conta dedicada, credencial criptografada, limites de processos e recursos e sandbox systemd. AF_NETLINK é permitido para descoberta de interfaces do Go/Pion. A guarda lê o estado como a conta do gravador. Sua saída manda o systemd parar somente a unidade do viewer.

Limites da guarda são CPU total acima de 85% por 30 s, memória disponível abaixo de 200 MiB por 15 s, temperatura acima de 70 °C, OOM do viewer e estado principal com mais de 90 s sem heartbeat válido. Falha do observador também encerra o viewer. O timer de recuperação verifica 60 s de recursos seguros e prontidão do gravador antes de tentar reativá-lo. A existência de um sensor válido é requisito desta proteção.

A recuperação só atua quando o viewer está habilitado. Para manutenção, `rollback` desabilita o timer e para viewer e guarda. Os limites continuam aplicáveis mesmo quando uma câmera cai. Capacidade de clientes simultâneos requer medições na instalação de destino.

## Verificação

Obtenha a CA pública pela rota `/certificado.crt` e confira sua impressão digital por um canal confiável da instalação antes de utilizá-la. O comando usa essa CA para validar a cadeia e o endereço do servidor.

```sh
sudo python3 gerenciar.py verify --config config.local.json --ca CA-CONFERIDA.crt
systemctl status sentinella-portable.service sentinella-portable-protecao.service
journalctl -u sentinella-portable-recuperacao.service -n 30 --no-pager
```

`verify` exige NVR, viewer, guarda e timer ativos, HTTPS 200 na raiz e 401 em `/api/cameras` sem login. Esse teste confirma acesso e autenticação das rotas. Confira separadamente as gravações por câmera, segmentos encerrados, catálogo e retenção durante a observação de clientes.

## Rollback e remoção

```sh
sudo python3 gerenciar.py rollback --config config.local.json
sudo python3 gerenciar.py remove --config config.local.json
```

`rollback` desabilita e encerra a integração do viewer. Pode ser revertido com `start`. `remove` verifica hashes e remove somente unidades e helpers registrados no manifesto de instalação. Estado, chave criptografada, releases, conta e manifesto são preservados para recuperação. Arquivos alterados exigem revisão antes de remover. Os dados privados preservados precisam continuar protegidos pelas permissões originais.

A integração gerencia seus próprios arquivos. O backend gateway/motor, a configuração e a unidade do NVR e o conteúdo do armazenamento têm ciclos de manutenção próprios. O backup do cofre requer também uma estratégia de recuperação da chave do host systemd. A proteção atual depende do host e das permissões de root.

## Testes locais e procedência

```sh
python3 -m unittest -v test_local.py
```

Os testes simulam kernel e systemctl para verificar configuração, renderização, ELF/hash, indisponibilidade de câmera, estado atrasado com progresso válido, recusa de heartbeat expirado ou de outro processo e recuperação sem controle do NVR. Esta distribuição foi preparada localmente. Instalação real, integração do sensor, credenciais systemd e reboot devem ser validados no ambiente de destino.

O produtor opcional de progresso independente é um exemplo de integração e não é instalado no gravador. O gravador e suas políticas de armazenamento são dependências externas.

## Licenças

Os scripts próprios deste componente seguem MIT, conforme LICENSE. Os binários go2rtc e suas dependências requerem os avisos upstream da distribuição, incluindo `LICENSE-go2rtc.txt` e `LICENCAS-DEPENDENCIAS.txt`. A procedência e licença por fonte constam em `LICENCAS.json`. A distribuição completa deve preservar os avisos e fontes correspondentes aos hashes dos binários.
