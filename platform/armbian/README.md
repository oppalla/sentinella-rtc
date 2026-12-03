# Integração Linux ARMv7

Leia [LEIA-ME.md](LEIA-ME.md). A configuração usa somente exemplos fictícios e deve ser adaptada por cada operador, fora do Git. O gerenciador renderiza unidades sem root e exige root somente para instalar/configurar serviços no destino escolhido.

Esta integração depende de um gravador existente, com estado recente, processos identificáveis por cgroup e relay RTSP local em127.0.0.1:8554. Os aliases do relay devem corresponder aos cinco IDs cadastrados. Um produtor opcional de progresso independente é fornecido como exemplo em integracao_nvr; ele não é instalado automaticamente no gravador.

Os comandos de instalação modificam o destino quando executados deliberadamente. Eles não são chamados pelo build, auditoria ou empacotamento. Nenhuma instalação em outro dispositivo é necessária para a revisão de privacidade deste repositório.

No ZIP ARM gerado, os helpers ficam em installation e os binários em bin. Ajuste os caminhos ilustrativos do guia para `../bin/sentinella-rtc` e `../bin/go2rtc-viewer-armv7`, usando hashes do manifesto do pacote atual.

Rollback desativa reversivelmente a integração viewer; não restaura automaticamente outra versão. Upgrade divergente é recusado para revisão. Remove valida hashes e preserva estado, cofre, chave, conta e releases. O gravador e seus dados não são gerenciados pelo instalador.

Requisitos: Python3.10+, systemd com credenciais criptografadas e cgroupsv2, /run em tmpfs, conta dedicada e sensor térmico disponível. NTP local e operação semWAN são procedimentos opcionais, descritos na pasta superior; nenhuma regra de roteador ou configuraçãoChrony é aplicada automaticamente.
