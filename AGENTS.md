# Continuidade e revisão

Este repositório contém somente fontes e exemplos genéricos. Leia README.md, docs/BUILD.md e docs/PRIVACY-AUDIT.md. Não pressupõe acesso a dispositivos, contas, chats históricos ou diretórios de uma instalação existente.

- O proprietário autorizou tornar públicos os fontes e a release 0.6.3 após revisão de privacidade. Isso não autoriza dados operacionais, acesso a dispositivos ou deploy. Novas publicações exigem escopo autorizado e verificações pertinentes; revisão, teste ou merge não dão autorização por si.
- Para a auditoria, não é necessário instalar nada em outro dispositivo. Trabalhe com fontes, metadados Git e fixtures locais.
- Nunca use câmeras, logins, cofres, certificados ou capturas reais nos testes. Não inclua descobertas sensíveis em issues; registre apenas arquivo/linha, categoria e gravidade.
- src/windows e src/linux são árvores de plataforma separadas. src/engine mantém o motor adaptado e sua atribuição upstream. Não substituir motores de gravadores externos.
- Os nomes CAM01–CAM05 e hosts de documentação são exemplos. Nenhum novo commit deve incluir rede, caminhos, contatos, usernames ou apelidos de uma implantação.
- Não versionar out, dados de estado, logs, arquivos criptografados, tokens, arquivos de mídia ou imagens, mesmo que pareçam ser apenas evidência de teste.
- Execute os testes pertinentes à alteração e atualize os relatórios sanitizados. Não invente execução ARM, teste de boot, teste físico ou máquina limpa com cache vazio.
- references.json fixa artefatos de software, não hashes de senha. Ao mudar código, explique a alteração, teste e atualize a referência deliberadamente; não desative comparações para ocultar divergências.
- Não execute install/setup/start/remove/rollback contra uma instalação existente como parte desta revisão. Esses comandos exigem um destino explicitamente escolhido pelo operador.
- Nenhuma inclusão de colaborador, app, chave de acesso ou mudança de visibilidade faz parte da auditoria do código.
