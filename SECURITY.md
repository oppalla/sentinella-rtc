# Segurança e privacidade

Não compartilhe senhas, tokens, URLs autenticadas, endereços de dispositivos, capturas de rede, screenshots, vídeos ou logs de instalações em issues e pull requests. Ao reportar um possível vazamento, indique somente arquivo/linha e categoria, sem copiar o valor sensível.

A revisão inicial de privacidade foi concluída; o [resumo público](docs/PRIVACY-REVIEW.md) define o escopo e os limites. O proprietário autorizou a publicação dos fontes e da release 0.6.3. Revisões, merges e testes não autorizam realizar deploy, publicar dados operacionais ou criar automações que recebam dados de uma instalação. Descobrir e corrigir um problema não autoriza publicar o histórico anterior que o contenha.

Os testes usam somente dados sintéticos e serviços loopback. Estado e configurações de execução pertencem ao ambiente do operador e não ao repositório. DPAPI e criptografia do cofre não tornam seus arquivos adequados para versionamento.
