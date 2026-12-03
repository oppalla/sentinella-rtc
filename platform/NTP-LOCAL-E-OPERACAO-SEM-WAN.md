# Sincronização NTP local para um NVR com internet bloqueada

Um NVR que grava streams locais pode sincronizar o relógio com um servidor NTP da LAN e operar com saída WAN bloqueada no roteador. Esse arranjo preserva uma referência de horário para os nomes dos vídeos, o catálogo e a retenção, inclusive após reinício em equipamentos sem relógio de hardware disponível.

## Preparação e configuração

Identifique o endereço estável do NVR e o servidor NTP confiável da LAN. Permita UDP 123 entre eles. Preserve cópia da configuração do cliente Chrony antes de alterar as fontes.

No arquivo principal de configuração, use o endereço do servidor local no lugar de `<IP_NTP_LOCAL>`.

```conf
server <IP_NTP_LOCAL> iburst minpoll 6 maxpoll 10
```

Revise também as diretivas `server`, `pool`, `peer`, `sourcedir` e os arquivos incluídos. Para usar exclusivamente a fonte local, desative o carregamento das fontes públicas e das fontes recebidas por DHCP. Preserve a compensação de frequência e as opções de ajuste existentes que forem adequadas à distribuição.

Confira a configuração efetiva com `chronyd -p`, reinicie o serviço Chrony e verifique sua habilitação para o boot. O nome da unidade e os caminhos podem variar conforme a distribuição. Um servidor NTP sem NTS ou chave compartilhada depende da confiança e dos controles de acesso da LAN.

## Bloqueio no roteador

Configure uma regra que bloqueie a saída WAN do NVR e permita os fluxos locais necessários às câmeras, à administração, ao acesso às gravações e ao servidor NTP. Considere IPv4, IPv6 e cada rota de provedor disponível. Registre a configuração efetiva do equipamento e valide o comportamento após reiniciar e após trocar de provedor.

Planeje um procedimento de manutenção para atualizações do sistema quando o bloqueio impedir o acesso aos repositórios. A disponibilidade e a precisão do servidor NTP local precisam ser verificadas junto à operação do NVR.

## Critérios de validação

- `chronyc -n sources` apresenta o servidor local com `^*`, indicando seleção para sincronização.
- `chronyc tracking` apresenta a referência esperada, amostras recentes e `Leap status: Normal`.
- A configuração efetiva contém somente as fontes de horário pretendidas.
- Os testes externos falham conforme a política aplicada. Para distinguir resolução de nomes de bloqueio de tráfego, teste destinos por nome e por IP e avalie os registros do firewall.
- Os acessos locais ao NVR continuam funcionando e segmentos novos são encerrados, publicados e catalogados por câmera.
- A montagem, o espaço livre, a retenção e os contadores de reinício são conferidos junto ao progresso dos streams.

Valide estes critérios no seu próprio ambiente; o documento não inclui dados ou resultados de uma rede específica.

Este guia usa parâmetros genéricos para integração futura ao repositório. A revisão de publicação deve conferir as instruções na distribuição e no roteador de destino, junto às licenças, ao inventário de arquivos e à auditoria de dados privados do projeto.
