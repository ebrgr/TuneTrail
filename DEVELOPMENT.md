# Desenvolvimento local

TuneTrail registra escutas e fornece uma API compatível com ListenBrainz e uma interface web Go. Não é necessário Docker nem PostgreSQL para desenvolver. O esquema consolidado do SQLite é a versão 3; as migrações são executadas na inicialização.

## Preparação e execução

Instale Go na versão indicada por `go.mod` e `make`. A aplicação e seu processamento de imagens compilam com `CGO_ENABLED=0`, sem compilador C ou libvips. Node.js é necessário para os testes dos pequenos scripts da interface e para o site de documentação. O detector de corridas (`make api.race`) usa CGO e exige compilador C.

```sh
make setup       # módulos Go, Delve local e .env se ainda não existir
make api.dev     # API e interface em http://127.0.0.1:4110
make check       # Go sem CGO, vet, testes da interface e suíte e2e (make e2e)
make e2e         # só as jornadas de ponta a ponta, em dados fictícios descartáveis
make api.race    # opcional: detector de corridas, requer compilador C
make build       # binário ./tunetrail com templates e assets incorporados
make multiuser.check  # só a jornada multiusuário (também incluída em make e2e)
```

A raiz permite selecionar um perfil, `/<slug>` abre sua página e `/admin` acessa a administração. O `.env` é carregado pelo Makefile e pela configuração do VS Code, não por `go run` diretamente. Dados locais ficam em `.local/tunetrail` (configurado em `TUNETRAIL_CONFIG_DIR`); não os use para testes destrutivos. Consulte `docs/src/content/docs/guides` para importação e configuração.

O React foi removido. `KOITO_WEB_UI` pode ser omitida ou definida como `go`; o antigo valor `react` impede a inicialização com mensagem explícita. Para voltar a uma versão antiga é necessário planejar separadamente a compatibilidade do banco e dos dados posteriores ao backup.

## Depuração

No VS Code, instale a extensão Go e use **TuneTrail: Desenvolvimento Go (localhost:4110)** com F5. O Delve inicia a aplicação e abre o navegador quando ela estiver pronta. Pare uma instância anterior se a porta estiver ocupada. `make api.debug` inicia o Delve no terminal. Reinicie o servidor após alterar código, templates ou assets incorporados.

## Estrutura e validação

`cmd/api` contém a entrada; `engine` concentra rotas e handlers; `internal/webui` e `internal/adminui` implementam as páginas públicas e administrativas; `internal/db/sqlite` e `db/migrations_sqlite` contêm persistência e migrações. `internal/importer`, `internal/relay`, `internal/catalog` e `queue` cuidam das demais operações. A documentação Astro fica em `docs`; `make docs.dev` exige suas dependências próprias.

O esquema é montado por `001`, `002` (legadas) e `003_consolidated_schema.sql`, que leva um banco legado v2 ao esquema do TuneTrail num único passo (`DB_ALTERATIONS.md`). O esquema está congelado desde 29/11/2026 (decision-017): qualquer mudança depende de autorização explícita do mantenedor. Uma mudança autorizada é um arquivo novo (`004_…`); a `003` não é editada depois de publicada. Bancos das versões de desenvolvimento 3 a 33 são recusados antes da validação de layout, distinguidos pelo `PRAGMA application_id`; fixtures mínimas com WAL verificam a recusa nos dois nomes de arquivo, sem reproduzir a cadeia histórica. `TestFrozenMigrationFiles` fixa os nomes e hashes das migrações embedded 001–006 e a versão corrente 6; `TestFrozenSchemaManifest` compara os layouts suportados 3–6 com uma referência independente. Os manifestos em `internal/db/sqlite/testdata/frozen_migrations.json` e `frozen_schema.json` não são regenerados pelos testes: atualizar qualquer referência de esquema exige autorização explícita para a mudança correspondente. As migrações autorizadas 004–006 e seus testes permanecem.

`make e2e` roda as jornadas de `scripts/e2e.py` (administração, páginas públicas, permissões, isolamento, migração, encerramento) contra o binário real, com bancos novos e migrados criados em diretórios descartáveis, sem acessar o banco configurado em `.env`; o que cada jornada cobre está em `scripts/README.md`. Para validar uma cópia de banco de exemplo, use `python3 scripts/validate_multiuser.py --binary ./tunetrail --example-db /caminho/copia.db`; o original é aberto somente para leitura. A prévia fictícia isolada é iniciada por `make ui.preview`. Para ver o servidor real com dados fictícios (perfis, escutas, capas), use `make demo` e `make demo.stop`: pasta temporária, porta 14180 e nenhuma chamada externa (detalhes em `scripts/README.md`).

### Camadas e imports

`internal/architecture` contém um teste que lê os imports do código de produção (arquivos `.go` que não terminam em `_test.go`) e falha quando um pacote depende do que não deve. Ele roda com `go test ./...`, portanto em `make check`; para rodar só ele: `go test ./internal/architecture`.

| Regra | O que proíbe |
| --- | --- |
| `web-without-sqlite` | `internal/adminui`, `internal/webui`, `internal/adminweb` e `engine/handlers` alcançarem `internal/db/sqlite`, mesmo por intermédio de outro pacote |
| `only-engine-imports-sqlite` | qualquer pacote além de `engine`, que monta o programa, importar `internal/db/sqlite` |
| `sql-only-in-sqlite` | fora de `internal/db/sqlite`, importar `database/sql` ou um driver SQL, ou escrever comandos SQL em strings |
| `core-without-adapters` | `internal/ingest`, `internal/models` e `internal/db` alcançarem `internal/db/sqlite`, `internal/mbz` ou a interface web (`adminui`, `adminweb`, `webui`, `webassets`, `engine`) |
| `domain-without-interface` | um pacote de domínio importar `adminui`, `webui` ou `engine` (e subpacotes). Domínio é todo pacote fora de `engine/...`, `adminui`, `webui` e `cmd/...`, inclusive os novos |
| `sqlite-without-new-business-imports` | `internal/db/sqlite` importar um pacote do projeto fora da lista `sqliteBase` (contratos, tipos e auxiliares técnicos) |
| `leaf-stays-narrow` | um pacote folha importar um pacote do projeto fora da sua lista em `leafImports`. `internal/httpx` e `internal/settings` não importam pacotes do projeto; `internal/enrichment/types` importa só `internal/ingest`; `internal/relay/policy` importa só `internal/db`; `internal/imageurl` importa só `imagecache`, `internal/db` e `internal/models` (imports diretos) |

A regra `web-without-inverted-dependencies` impede `i18n` e `webassets` de importar `admin`, `adminweb` ou `adminui`, e impede `webui` de importar `adminui` (ISSUE-326). Os helpers HTTP e de reconhecimento de páginas ficam em `internal/httpx`; `adminweb` fornece as decisões de autorização para a navegação de `webassets`. A busca por SQL em strings reconhece apenas comandos com palavras-chave em maiúsculas, como o projeto os escreve. As migrações em `db/migrations_sqlite` fazem parte do adaptador SQLite.

A regra `adminui-without-cfg` impede `adminui` de importar `internal/cfg`: a configuração chega pela interface `adminui.Settings`, implementada em `engine`, e os contratos compartilhados ficam em `internal/settings` (ISSUE-328).

#### Exceções

SQLite usa os contratos de `internal/enrichment/types` e `internal/relay/policy`, sem importar as implementações de `internal/enrichment` e `internal/relay` (ISSUE-329). O registro em memória, os helpers de identidade e as validações locais ficam nas folhas; os clientes externos continuam nas implementações. O engine configura probe e log via `ConfigureRelayRuntime` uma única vez, antes dos workers; claim e resume recusam um store sem runtime. `FinishRelayBatch` mantém a liberação das leases e o log após o commit. `internal/db` não deve importar `internal/relay/policy`, para evitar ciclo.

Restam duas exceções SQLite de negócio: `internal/mbz` fornece caller e DTOs usados na verificação de ocorrência; `internal/dedup` fornece Receipt e a normalização Unicode compartilhada. Extrair o fechamento de modelos MBZ ou dividir o pequeno classificador de deduplicação fica fora desta refatoração. A exceção SQL de testfixtures permanece restrita ao suporte de testes.

O que já quebrava uma regra quando o teste foi criado está na lista `exceptions` de `internal/architecture/architecture_test.go`, com o motivo de cada item. **A lista só pode diminuir:** ao remover uma dependência, apague a entrada na mesma mudança (o teste falha enquanto houver exceção sem uso).

Quando o teste falhar, remova a dependência: declare no pacote que consome uma interface com o que ele precisa, ou leve o tipo compartilhado para um pacote de contratos (`internal/db`, `internal/ingest`, `internal/models`). Se não houver como, uma exceção nova precisa ser aprovada na issue que a introduz:

1. acrescente em `exceptions` a regra, o pacote que quebra a regra, o import proibido (ou `sqlStatement`) e um motivo que diga o que é usado e qual issue vai removê-lo;
2. registre a aprovação na tarefa do Backlog.md.

Um pacote renomeado ou movido faz o teste falhar até que os nomes nas regras sejam atualizados.

### Isolamento por perfil nas consultas (ISSUE-211)

O SQLite não tem segurança por linha: cada consulta a uma tabela com coluna `profile_id` precisa filtrar por ela, e nada no banco impede uma consulta nova de esquecer o filtro. `TestProfileIsolation`, em `internal/db/sqlite/profile_isolation_test.go`, torna a lacuna visível a cada mudança: ele deriva do esquema consolidado (`db/migrations_sqlite/003_consolidated_schema.sql`) as 22 tabelas que têm `profile_id`, percorre o SQL do Go de produção (`internal/db/sqlite`, `internal`, `engine`) e falha quando uma consulta toca uma dessas tabelas sem nomear `profile_id` nem constar da lista de exceções. Ele roda em `go test ./...` (portanto no `make check`), leva frações de segundo e não abre banco nem rede; a heurística e seus limites estão em `backlog/evidencias/issue-211/DESENHO.md`.

As exceções justificadas ficam em `internal/db/sqlite/profile_isolation_exceptions.go`, uma entrada por consulta com o motivo em uma frase. **A lista só pode apodrecer se o teste estiver verde:** o teste falha quando uma exceção deixa de casar com uma consulta atual, quando a justificativa está vazia e quando a entrada está duplicada.

Para registrar uma exceção nova (só nas categorias aceitas — catálogo compartilhado, administração, rotinas de retenção/saúde e trabalhadores por origem; qualquer outra consulta precisa ganhar o filtro):

1. rode `go test -run TestProfileIsolation ./internal/db/sqlite` e copie da falha o texto **normalizado** da consulta (a mensagem já o imprime com espaços colapsados) e o arquivo;
2. acrescente a entrada em `profileIsolationExceptions` com `file` (caminho relativo à raiz do módulo), `table` (a tabela por perfil tocada), `stmt` (o texto exato) e `reason` (uma frase em inglês, como o código);
3. rodou de novo? o texto precisa bater exatamente com o da falha — qualquer edição futura na consulta faz o teste falhar até a entrada ser atualizada, o que força a revisão;
4. registre a aprovação na tarefa do Backlog.md que introduz a consulta, e, se a consulta parecer realmente sem filtro, anote-a em `backlog/evidencias/issue-211/ACHADOS.md` para virar tarefa própria (o teste não substitui a segurança por linha; ver doc-046 §4.4).

Ao remover o filtro faltante de uma consulta, apague a exceção correspondente na mesma mudança — o teste falha enquanto ela ficar órfã.

## Arquivos da interface

Os HTMLs estão em `assets/templates/public/` e `assets/templates/admin/`; CSS, JS, ícones e temas ficam em subpastas de `assets/`. O Makefile exporta `TUNETRAIL_WEB_DIR` e `TUNETRAIL_LANGS_DIR` para o checkout. Para `go run`, `go test` ou Delve fora do Makefile, informe esses caminhos explicitamente. A produção procura `assets/` ao lado do executável real, com symlinks resolvidos; um override explícito inválido falha sem fallback.

A carga cria um snapshot em memória por processo. Reinicie após editar arquivos; não é necessário recompilar para editar HTML/CSS. Não há hot reload nesta entrega. Público e administração usam conjuntos separados de templates. A base de renderização da ISSUE-065 roda em `make ui.check`/`make check` e mantém versão de fixture 0.10, relógio e dados fixos, independentemente da versão publicada.

`make package OUT=/tmp/tunetrail-new.tar.gz` cria uma distribuição local com binário, assets, catálogos e licenças. O destino precisa ser novo. A opção de embed permanece futura.

### Formatação dos templates

Os arquivos em `assets/templates/{public,admin,shared}/` usam indentação de dois espaços, blocos estruturais separados e atributos longos em várias linhas. Mantenha juntos os textos com elementos em linha quando uma quebra acrescentaria espaço visível; expressões Go longas podem ter os argumentos em linhas separadas sem alterar o texto produzido. Não quebre strings de tradução nem valores de atributos. Use `{{-` e `-}}` pontualmente para preservar espaços nas fronteiras de blocos condicionais.

Os blocos seguem três prefixos (ISSUE-067): `page/...` para documentos e seções de página (`page/live`, `page/preview`, `page/home`), `partial/...` para componentes reutilizados (`partial/head`, `partial/sidebar`, `partial/card`) e `admin/...` para a administração (`admin/home`, `admin/sidebar`). O `<head>` existe uma vez, em `assets/templates/shared/head.html`, montado nos dois conjuntos pelo manifesto e chamado com `{{template "partial/head" (head "live"|"preview"|"admin" título)}}`; o tipo escolhe as folhas e os scripts da página, sempre com nomes literais em `asset`.

`make ui.check` roda `scripts/check_web_style.py`: nenhuma linha acima de 160 caracteres em `assets/templates/` e `assets/css/`. As únicas exceções são linhas que não podem ser quebradas sem mudar a saída: um único atributo sem espaços no valor (uma URL longa) ou uma única string literal de tradução.

`make ui.reference.check` compara bytes exatos com a base atual em `testdata/ui-reference/`, que inclui as URLs versionadas, o CSS derivado e os scripts de lifecycle. As bases históricas da ISSUE-065, da reformatação da ISSUE-066 e da ISSUE-106 permanecem intactas. A opção `--html-baseline` do comparador continua disponível para reproduzir a etapa histórica da 066, mas não é usada pelo gate atual. Mudanças de conteúdo exigem revisão; a comparação não ignora diferenças de whitespace para aprovar o gate.

Os alvos de teste do Makefile usam `-count=1`: mudanças nos arquivos externos lidos por `os.Root` não devem reaproveitar resultados anteriores do cache de testes Go.

### Verificação de cache e histórico

`make check` inclui os testes HTTP de cache, partida e condicionais e compara os 133 arquivos exportados com `testdata/ui-reference/`. As bases históricas da 065, da formatação da 066 e da 106 continuam intactas. A base atual inclui URLs versionadas, CSS derivado e scripts de restauração revisados; a versão de apresentação das fixtures permanece fixa entre publicações.

Para verificar navegadores reais, execute `PLAYWRIGHT_MODULE=/caminho/playwright make web.cache.check`. São necessários Chrome e Firefox instalados, Node com WebSocket nativo e OpenSSL. `CHROME_PATH` e `TUNETRAIL_TEST_FIREFOX_PATH` selecionam os executáveis; os padrões macOS apontam para Applications. Cada execução cria dados fictícios, perfis temporários e um certificado HTTPS descartável; não altera a confiança do sistema nem o perfil pessoal do navegador. O Firefox usa WebDriver BiDi nativo. O roteiro verifica cache, documento/scroll/filtros restaurados, fallback de capas, idioma, seleção de perfis, fuso inválido, logout, expiração, DELETE e formulários administrativos. O Chrome também verifica restauração offline.

Para guardar o relatório: `python3 scripts/validate_web_cache.py --binary ./tunetrail --output /tmp/relatorio-novo --browser chrome` (ou `firefox`/`https`). O diretório deve ser novo. Não adicione `page.route` nem desative o cache nessas medições. O proxy local registra os bytes e as requisições reais dos assets, complementando Resource Timing quando uma navegação inicial é recarregada pelo navegador. Cookies e senhas não entram no relatório.
