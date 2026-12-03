# Windows x64 — instalar, configurar e remover

1. Confira `SHA256SUMS` ou use o verificador Node descrito abaixo. Extraia o ZIP em uma pasta nova. Não sobreponha uma versão aprovada ou um diretório com estado privado.
2. Revise `cameras.example.json`: exatamente cinco IDs/nomes, IP vazio para informar no cadastro ou o IP da sua câmera, porta e `prelogin` por firmware. Não acrescente login ou senha nesse arquivo. CAM01..05 são exemplos, não endereços de câmeras reais.
3. Execute `configurar.cmd` como a conta que usará o servidor. Ele pede senha web oculta/repetida e login/senha LOCAL de cada câmera; usa stdin para transmitir ao gateway. Não é a conta de nuvem iCSee. O cadastro inicial não acessa as câmeras.
4. Execute `abrir-viewer.cmd`. O padrão atende somente o computador local em127.0.0.1:8444. O servidor e seu motor encerram quando a janela é fechada. Falha de porta não encerra outro processo.
5. Para outros dispositivos, escolha um IPv4 privado da interface Windows e inicie, por exemplo, `powershell.exe -NoProfile -File .\abrir-viewer.ps1 -Escutar <IP_PRIVADO>:8444`. O certificado é emitido para esse endereço. Confira o SHA256 da CA exibido pelo servidor antes de confiar nela no cliente. Instalação de confiança não é automática.

Os binários não exigem Go, Node ou FFmpeg para uso normal. `tools/verify.cjs` requer Node24 apenas se você escolher esse método de verificação, podendo verificar o ZIP sem extraí-lo: `node tools/verify.cjs <PACOTE.zip>`. `Get-FileHash` também confere o SHA256 do ZIP com a lista externa recebida por canal confiável. Integridade não autentica a origem de uma lista adulterada junto do arquivo.

## Estado e senhas

O iniciador usa `%LOCALAPPDATA%\SentinellaRTC\audit.1\state` e TLS privado em pasta irmã dedicada. Não abre nem migra automaticamente cofres de versões antigas. O gateway recebe `--data-dir` explícito. O DPAPI vincula o estado à conta Windows; copiar a pasta para outro computador não é um procedimento de migração. Cada instalação faz seu próprio cadastro.

Os segredos ficam transitoriamente em memória durante cadastro/autenticação e o servidor precisa decifrá-los para conectar às câmeras. DPAPI não protege contra comprometimento da conta/administrador. Nenhum segredo é incluído no ZIP, em argumentos de processo, no catálogo público ou em logs de teste publicados.

Para testar outra versão: use diretório de programa novo e estado novo, ou siga uma migração explicitamente testada. Para rollback deste pacote, feche normalmente seu iniciador e volte à versão anterior; não copie o cofre novo por cima de um cofre antigo. A remoção da pasta do programa preserva o estado privado. A remoção definitiva de estado/CA só deve ser feita pelo dono após backup e confirmação de que não são usados.

## Firewall e diagnóstico

Os executáveis que usam a rede são `bin/viewer.exe` (HTTPS) e `bin/go2rtc.exe` (câmeras/mídia). São novos caminhos para o firewall local. Uma falha local de permissão não prova câmera offline. Registre caminho e mensagem antes de alterar políticas.

O helper opcional `liberar-rede-local.ps1` cria somente regras TCP dos executáveis desta pasta, perfilPrivado e LocalSubnet. Exige administrador e execução explícita; não é chamado pelo iniciador. Portas padrão8444/8558 podem ser informadas ao helper se personalizadas. `-Remover` remove somente essas regras quando pertencem a este mesmo caminho. Não se cria regra WAN, roteador, nuvem ou confiança global de certificado.

Sem imagem: confirme perfil, codec suportado pelo cliente, permissões locais e câmera disponível. HEVC pode funcionar num Chrome e falhar num Edge isolado do mesmo computador. Receber somente áudio não prova que o servidor precise transcodificar. PTZ e voz dependem do protocolo/firmware; ACK não comprova movimento ou som físico.

`-ValidarSomente` valida estrutura do catálogo, binários e parâmetros do iniciador sem ler/coletar senha ou iniciar servidor. Ele não certifica acesso à câmera nem decodificação. O serviço Armbian e o NVR não são necessários para esse modo Windows direto por DVRIP.
