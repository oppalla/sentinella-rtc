# Auditoria independente antes de publicação pública

O objetivo é verificar que código, exemplos, metadados e histórico não revelem credenciais, rede, identidade de dispositivos ou dados de uma instalação pessoal. A revisão não exige instalar o software em outro destino.

A revisão inicial foi concluída em 2026-12-03. O [resumo sanitizado](PRIVACY-REVIEW.md) registra a referência revisada, a cobertura e os limites. Este documento mantém o procedimento para futuras revisões; a conclusão inicial não se estende automaticamente a novos commits.

## Escopo

1. Revisar todos os arquivos rastreados, branches, tags, blobs e commits enviados ao GitHub. Conferir autores/committers, e-mails, URLs e mensagens de commit, não apenas a árvore atual.
2. Procurar senhas, tokens, hashes de autenticação, chaves privadas, cofres, certificados operacionais, cookies, IDs de nuvem, MACs, UUIDs de volumes, seriais e nomes de dispositivos.
3. Revisar IPs, CIDRs, hostnames, domínios, URLs autenticadas, nomes de câmeras, contas de sistema, diretórios e exemplos. Classificar cada ocorrência como parâmetro técnico genérico, fixture, atribuição upstream ou possível dado de implantação.
4. Confirmar ausência de imagens, vídeos, áudio, capturas de rede, backups, arquivos compactados, binários pré-compilados, perfis de navegador, bancos e logs operacionais no histórico inicial.
5. Revisar também comentários, testes, exceções do auditor, licenças, exemplos de shell, scripts de instalação, arquivos ignorados e futuras automações. Um dado em arquivo ignorado não pode ser adicionado com force.
6. Verificar que a interface não contém link para domínio pessoal e que o frontend não envia mídia ou cadastro a destinos externos não documentados.
7. Preservar atribuição e licenças upstream. Nome de autor público de uma dependência ou endpoint público de fornecedor não deve ser confundido com identidade do operador, mas precisa ser identificado na revisão.

Endereços técnicos como loopback, exemplos reservados à documentação, multicast padronizado e sub-redes genéricas de testes podem ser necessários. Eles não devem corresponder a uma implantação. Registre a justificativa e sinalize qualquer ocorrência ambígua. O nome da conta proprietária no GitHub é metadado da plataforma; a revisão deve impedir detalhes pessoais adicionais no conteúdo e nos commits.

## Verificações locais

```sh
node tools/audit.cjs --self-test
node tools/audit.cjs
node tools/privacy-check.cjs
git status --short
git ls-files
git log --all --format=fuller
git rev-list --objects --all
```

O auditor de conteúdo tem exceções restritas a linhas conhecidas de fixtures/placeholders/constantes upstream, por hash. Elas precisam de revisão independente; não presumir segurança porque uma exceção passou. O verificador de privacidade cobre mídia, binários, identificadores e lista de arquivos. Ele é complementar, não uma garantia contra qualquer segredo arbitrário.

Se o proprietário quiser comparar termos privados conhecidos, um arquivo JSON de termos/padrões pode ser fornecido fora do repositório com `--private-denylist <ARQUIVO_FORA_DO_REPOSITORIO>`. Não incluir esse arquivo, seus valores ou seus resultados detalhados no GitHub. A ferramenta imprime apenas regra, arquivo e linha.

## Critério de encerramento

O agente auditor deve produzir relatório com commit revisado, escopo, ferramentas, achados, gravidade, arquivo/linha e limites. Não copiar o valor de qualquer segredo encontrado. Corrigir achados, limpar o histórico que seria divulgado se necessário e revisar o commit final novamente.

Uma auditoria aprovada não muda visibilidade automaticamente. O repositório permanece privado até o proprietário solicitar expressamente a publicação. Não criar convite, token, app, deploy, workflow com acesso a segredos ou permissão adicional para cumprir esta revisão.
