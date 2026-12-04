# Revisão de privacidade

## Resultado e referência

Em 2026-12-03, uma revisão independente assistida por IA não confirmou dados de uma instalação pessoal nos fontes, exemplos, metadados e histórico examinados. Um coordenador conferiu os resultados, solicitou o fechamento das lacunas preliminares e repetiu os verificadores de conteúdo e de termos privados sem alertas.

Referência da revisão detalhada:

- Commit: `e12e019d35141fbd281900553f0ce11ee5569190`.
- Árvore Git: `0197373070ecd51813553fe52cf873b4569d5560`.
- 574 arquivos rastreados e um commit alcançável no checkpoint inicial.

A preparação posterior para publicação atualiza somente a documentação. O commit final deve ser conferido contra esta referência e passar novamente pelos verificadores antes de qualquer mudança de visibilidade.

## Cobertura

A revisão procurou credenciais, material criptográfico, identificadores de dispositivos, endereços de instalações, caminhos pessoais, arquivos operacionais e metadados de autoria. Foram examinados o histórico alcançável, branches e tags, além das superfícies GitHub existentes: issues, comentários, anexos, colaboradores, pull requests, releases e execuções Actions.

Os detectores produziram 792 grupos de candidatos, com 3292 ocorrências sobrepostas. Todos foram classificados, sem candidatos pendentes. Essas contagens incluem exemplos técnicos, constantes de protocolo, atribuições de terceiros e falsos positivos; não representam dados pessoais encontrados.

Foram revisadas 15 exceções restritas dos verificadores. Vinte arquivos relevantes coincidiram integralmente com os fontes oficiais do go2rtc na tag v1.9.14, após normalização de finais de linha. Isso sustenta a procedência dos exemplos upstream, sem atribuí-los a uma instalação deste projeto.

No checkpoint remoto, o repositório era privado, com somente o proprietário como colaborador. A única issue continha instruções de auditoria, sem comentários ou anexos. Não havia pull requests, releases, workflows ou execuções Actions. Não foram identificadas correções necessárias de fonte ou histórico por motivo de privacidade.

## Limites

- Detectores heurísticos e revisão por candidatos podem deixar escapar segredos ou identificadores desconhecidos.
- A revisão de privacidade não é uma auditoria completa de segurança, funcionalidade ou dependências.
- A correspondência com upstream demonstra procedência; não prova que todo exemplo upstream seja sintético ou que todos os módulos sejam adequados a qualquer uso.
- A análise estática não certifica ausência de tráfego externo em toda configuração possível de módulos de terceiros.
- A conclusão se restringe ao conteúdo e às superfícies acessíveis no checkpoint. Alterações futuras e retenções internas inacessíveis da plataforma não estão cobertas.
- Não houve instalação em outro destino, acesso a câmeras reais ou teste físico como parte desta auditoria. Compatibilidade de firmware, reboot e capacidade prolongada continuam sujeitos à validação de cada instalação.

## Continuidade

O procedimento está em [PRIVACY-AUDIT.md](PRIVACY-AUDIT.md) e [AUDITOR-PROMPT.md](AUDITOR-PROMPT.md). Antes de publicar uma nova revisão, conferir o diff e o histórico, repetir os verificadores e revisar novas superfícies remotas. Termos privados de comparação e relatórios operacionais detalhados devem permanecer fora do repositório.

A conclusão da revisão não autoriza publicação automática. Após a revisão, o proprietário autorizou tornar públicos os fontes e a release 0.6.3. Pacotes devem derivar desta árvore de fontes, passar pela conferência de integridade e por revisão de dados pessoais também em binários e metadados. Essa autorização não inclui acesso a uma instalação ou publicação de dados operacionais.
