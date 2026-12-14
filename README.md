# nn

nn é uma linguagem de sistemas com sintaxe inspirada em C# e compilação antecipada para código nativo via C. Consulte a [especificação da linguagem](SPEC.md) para conhecer os tipos, os módulos e os recursos da linguagem.

## Compilar e executar

Os comandos abaixo são para PowerShell, na raiz do repositório. É necessário ter Go na versão indicada em [`go.mod`](go.mod) e GCC no `PATH`. Para os exemplos com janela, áudio ou decodificação de imagens, use um GCC para Windows com as bibliotecas nativas correspondentes.

```powershell
New-Item -ItemType Directory -Force build | Out-Null
go build -o build/nnc.exe .
.\build\nnc.exe run examples/language/hello.nn -o build/hello.exe
```

`nnc build` aceita arquivos `.nn` e `.nnui`. Use `--emit-c` para manter o C gerado, `--emit-nn` para manter a tradução intermediária de um `.nnui` e `--release` para compilar com otimizações. Sem `-o`, o executável é criado ao lado da fonte.

## Estrutura

| Caminho | Responsabilidade |
| --- | --- |
| [`compiler/`](compiler/) | Léxico, parser, carregamento de imports, checagem de tipos e geração de C. |
| [`compiler/nnui/`](compiler/nnui/) | Frontend declarativo que traduz `.nnui` para `.nn`. |
| [`internal/cli/`](internal/cli/) | Comandos `build` e `run`, invocação do GCC e gerenciamento dos artefatos. |
| [`std/`](std/) | Biblioteca padrão em nn e implementações nativas em C. Os [módulos](SPEC.md#módulos-e-biblioteca-padrão) são organizados por domínio. |
| [`examples/`](examples/) | Exemplos de [linguagem](examples/language/), [aprendizado de máquina](examples/learning/), [gráficos](examples/graphics/), [jogos](examples/games/) e [desktop](examples/desktop/). |
| [`tests/integration/`](tests/integration/) | Programas que exercitam o compilador e a biblioteca padrão. |
| [`benchmarks/`](benchmarks/) | Programas para medir desempenho. |

O ponto de entrada do executável fica em `main.go`. O pacote Go `nn/ui` mantém o caminho histórico do frontend NNUI; código novo pode importar `nn/compiler/nnui`.

Em `std/`, os módulos são nomeados pelo que oferecem. Por exemplo, importar `std/math/matrix.nn` disponibiliza álgebra matricial sem incluir diferenciação ou otimizadores. Os exemplos podem combinar essas capacidades para um caso de uso, como treinar uma rede ou montar uma interface com gráficos de dados.

## Verificação

```powershell
go test ./...
.\build\nnc.exe run tests/integration/graphics_ui.nn -o build/graphics_ui.exe
.\build\nnc.exe run benchmarks/sieve.nn --release -o build/sieve.exe
```

O teste de integração exercita desenho em memória, interação simulada e edição de texto sem abrir uma janela.

Para verificar as operações optativas e o salvamento atômico no Windows:

```powershell
.\build\nnc.exe run tests/integration/opt_in_helpers.nn -o build/opt_in_helpers.exe
.\build\nnc.exe run tests/integration/grapheme.nn -o build/grapheme.exe
.\build\nnc.exe build tests/integration/atomic_file.nn -o build/atomic_file.exe
.\tests\integration\atomic_file.ps1 -Executable build/atomic_file.exe
```
