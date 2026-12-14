# Especificação da Linguagem **nn**

**nn** é uma linguagem de programação de sistemas compilada AOT (Ahead-of-Time), com sintaxe inspirada em C#, controle de baixo nível equivalente a C, tempo de compilação extremamente baixo e apenas as abstrações essenciais para produtividade, segurança e performance.

## Princípios de Design

1. **Controle de baixo nível**: Ponteiros explícitos (`T*`), layout de memória previsível (`struct` sem headers/vtables), aritmética de ponteiros, `sizeof(T)`, `cast<T>(expr)` e FFI direto com C (`extern`).
2. **Baixo tempo de compilação**: Gramática simples sem ambiguidades, sem pré-processador de macros textual e sem templates arbitrários. Compilador nativo (`nnc.exe`) transpilando diretamente para C11 + compilação AOT via GCC (`-O0` por padrão; `-O3 -march=native` com `--release`).
3. **Abstrações essenciais (Navalha de design)**:
   - **Incluído**:
     - Slices / `Span<T>` nativos (`T[]` ou `Span<T>`, `{ T* ptr; usize len; }`) e slicing `arr[a..b]`
     - `str` (`string`): slice UTF-8 imutável `{ const u8* ptr; usize len; }` com comparação por valor (`==`, `!=`)
     - `defer`: limpeza determinística no fim de escopo (incluindo `return`, `break` e `continue`)
     - `foreach`: iteração ergonômica sobre slices, arrays fixos e `str`
     - `var`: inferência de tipo local
     - `struct` com métodos zero-cost (`this` implícito por ponteiro)
     - Exceções leves (`try` / `catch` / `finally` / `throw` + tipo `Error { str message; i32 code; }`) via `setjmp`/`longjmp` thread-local sem alocação no heap
     - Operações assíncronas (`async` / `await` / `Task<T>`) sobre threads nativas do SO com propagação de exceções no `await`
     - Funções genéricas com especialização explícita em compilação e callbacks tipados com convenção C.
   - **Excluído**: Sem Garbage Collector, sem classes/herança/polimorfismo dinâmico, sem propriedades mágicas ou sobrecarga de operadores definida pelo usuário.
4. **Performance**: Zero runtime VM/GC, execução nativa AOT e controle manual total quando necessário.

## Tipos Primitivos e Compostos

- **Inteiros com sinal**: `i8` (`sbyte`), `i16` (`short`), `i32` (`int`), `i64` (`long`), `isize` (`nint`)
- **Inteiros sem sinal**: `u8` (`byte`), `u16` (`ushort`), `u32` (`uint`), `u64` (`ulong`), `usize` (`nuint`)
- **Ponto flutuante**: `f32` (`float`), `f64` (`double`)
- **Outros primitivos**: `bool`, `char`, `void`, `str` (`string`), `Error`
- **Compostos**:
  - Ponteiros: `T*` (ex: `int*`, `void*`)
  - Arrays fixos (stack): `T[N]` (ex: `int[8] buf;`), conversíveis implicitamente para `T[]`
  - Slices / Spans: `T[]` ou `Span<T>`
  - Tasks assíncronas: `Task<T>`
  - Estruturas: `struct Nome { ... }`

## Módulos e Biblioteca Padrão

`import "caminho/arquivo.nn";` resolve caminhos relativos ao arquivo que declara o import e carrega cada arquivo apenas uma vez. A diretiva `cfile` também resolve caminhos relativos ao arquivo que a declara.

Um arquivo pode declarar `module nome;` para ter seu próprio espaço de nomes.
Em um módulo, só declarações de nível superior marcadas `public` são
exportadas. O consumidor escreve `import "caminho/arquivo.nn" as alias;` e usa
`alias.Nome` para acessar um tipo, uma constante ou uma função pública.
Arquivos sem `module` mantêm a semântica dos imports antigos; também podem
importar um módulo com um alias. Imports de módulos não reexportam seus imports.

| Módulo | API |
| --- | --- |
| `std/memory.nn`, `std/process.nn`, `std/assert.nn` | Operações em memória, saída explícita do processo e asserções. |
| `std/io/console.nn`, `std/io/file.nn` | Saída de texto e escrita em arquivos. |
| `std/math.nn`, `std/math/geometry.nn`, `std/math/random.nn` | Funções escalares, geometria 2D (`Vec2f`, `Rectf`) e geração pseudoaleatória (`RngNext`, `RngFloat`), respectivamente. |
| `std/math/matrix.nn`, `std/math/activations.nn` | Matrizes densas e operações algébricas; transformações ReLU e sigmoide em módulo próprio. |
| `std/math/autodiff.nn`, `std/math/optimization.nn` | Diferenciação automática em modo reverso; otimização por gradientes. Importe `std/math/optimization/sgd.nn` para usar apenas SGD. |
| `std/string.nn`, `std/text/format.nn`, `std/text/line_buffer.nn` | Operações com strings, formatação em buffer e armazenamento mutável de uma linha de texto. |
| `std/gfx/canvas.nn`, `std/gfx/sprites.nn` | Desenho 2D em memória com `Canvas` e manipulação de folhas de sprites já em memória, sem dependência de janela ou decodificador. |
| `std/gfx/image/decode.nn`, `std/gfx/image/sprites.nn` | Decodificação de imagens para `Canvas` e carregamento de folhas de sprites do disco. Usam o backend WIC do Windows. |
| `std/gfx/image/ppm.nn` | Exportação de pixels para PPM sem depender de `Canvas` ou do backend WIC. |
| `std/gfx/camera.nn`, `std/gfx/particles.nn` | Transformação de coordenadas para a tela; simulação e desenho de partículas. |
| `std/input/codes.nn`, `std/time.nn` | Códigos de teclado e mouse; espera em milissegundos com backend Windows. Podem ser importados sem criar uma dependência de janela. |
| `std/window.nn`, `std/gfx/gpu.nn` | Janelas, eventos e apresentação de um `Canvas`; renderização acelerada via OpenGL/WGL no Windows. |
| `std/audio.nn` | Mixer, carregamento de sons e sintetizador, com backend Windows. |
| `std/ui/context.nn`, `std/ui/controls.nn`, `std/ui/charts.nn`, `std/ui/editor.nn` | Layout, tema e interação; controles; gráficos de dados; editor de texto. Importe as extensões de UI que usar. |

Os caminhos `std/core.nn`, `std/dl.nn`, `std/dl/*.nn`, `std/game.nn`, `std/gfx.nn`, `std/gfx/{audio,game,image,window}.nn`, `std/ui.nn` e `std/ui/widgets.nn` seguem disponíveis para código que já faz esses imports. Em código novo, prefira os módulos de cada capacidade.

O `nnc` traduz `.nnui` com os módulos de controles e gráficos de dados. Se um arquivo `.nnui` antigo usava símbolos de outros módulos sem importá-los (por exemplo, áudio ou o editor de texto), declare o import correspondente no arquivo.

### Operações optativas

A indexação de um array, span ou ponteiro mantém o acesso direto. Para validar
um índice ou intervalo antes do acesso, importe `std/span.nn` com um alias:
`spans.TryGet::<u8>(bytes, index, &value)` devolve um elemento e
`spans.TrySlice::<u8>(bytes, start, end, &view)` devolve uma vista do intervalo
`[start, end)`. Os dois retornam `false` e preservam a saída quando não podem
atender ao pedido.

- `std/memory/buffer.nn`: `TryReserve::<T>` recebe a capacidade em elementos e `TryReserveBytes` é a versão para bytes. Admitem um ponteiro alocado com a API de memória ou um ponteiro nulo com capacidade zero. Se a realocação falhar ou o tamanho em bytes não couber em `usize`, preservam ponteiro, capacidade e dados. Em caso de sucesso, use o ponteiro atualizado: a alocação pode ter mudado de endereço.
- `std/io/transfer.nn`: `ReadExact` e `WriteAll` trabalham com streams abertos pelo chamador. `FileTransfer` informa o número de bytes efetivamente transferidos e um estado: `FILE_TRANSFER_OK`, `FILE_TRANSFER_EOF`, `FILE_TRANSFER_ERROR` ou `FILE_TRANSFER_INVALID`. Uma falha pode transferir um prefixo; o chamador continua responsável pelo stream e deve verificar o fechamento ou a descarga de uma escrita com buffer.
- `std/io/atomic_file.nn`: `AtomicWriteFile` cria ou substitui um arquivo por uma única renomeação depois de escrever o conteúdo em um temporário vizinho. O backend Windows requer um caminho UTF-8 sem NUL em uma unidade local e um diretório pai estável. A operação não promete durabilidade após queda, retenção de metadados ou atomicidade em rede.
- `std/text/utf8.nn`: `TryDecodeUTF8` lê um valor escalar e sua largura em bytes; `TryNextUTF8` avança uma posição em bytes. Entrada inválida ou truncada deixa as saídas intactas. Isso não altera a semântica em bytes de `str`.
- `std/text/grapheme.nn`: `TryNextGrapheme` percorre os grafemas estendidos padrão do Unicode 17.0.0, conforme o UAX #29. Inicie a posição em zero e reaproveite a posição atualizada a cada chamada. O resultado referencia os bytes do texto original, sem alocação. Um byte inválido encerra o grafema válido anterior; uma chamada a partir desse byte retorna `false` sem avançar.

### Funções genéricas e callbacks

Declare parâmetros de tipo após o nome da função, como em `T Identity<T>(T value)`, e indique os tipos na chamada, como em `Identity::<i32>(7)`. Funções genéricas são de nível superior e síncronas; os argumentos de tipo podem ser tipos primitivos, structs nomeadas ou ponteiros. Cada especialização é checada e compilada para os tipos concretos. Não há inferência de argumentos de tipo nem declaração de estruturas genéricas.

Um tipo como `fn(i32, void*) -> i32` é um ponteiro para função com convenção de chamada C. É possível passar uma função nomeada e síncrona como argumento, armazená-la em uma variável ou recebê-la de uma função C, desde que as assinaturas sejam compatíveis. Contexto adicional pode ser passado como parâmetro comum, por exemplo `void*`. Closures, funções assíncronas como callbacks e convenções de chamada alternativas não fazem parte desse recurso.

## Exemplo (Sintaxe Inspirada em C#)

```csharp
extern int printf(char* fmt, ...);
extern void* malloc(usize size);
extern void free(void* ptr);

struct Vec2 {
    public f32 x;
    public f32 y;

    public f32 Dot(Vec2 other) {
        return this.x * other.x + this.y * other.y;
    }
}

void PrintSlice(Span<int> nums) {
    foreach (var n in nums) {
        printf("%d ", n);
    }
    printf("\n");
}

int Main() {
    int[4] arr = { 10, 20, 30, 40 };
    PrintSlice(arr[1..3]); // slice { 20, 30 }

    int* raw = cast<int*>(malloc(sizeof(int) * 4));
    defer free(raw);
    raw[0] = 99;

    str msg = "Olá nn!";
    printf("%.*s (len=%zu)\n", cast<int>(msg.len), msg.ptr, msg.len);
    return 0;
}
```
