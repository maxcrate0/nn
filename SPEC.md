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
   - **Excluído**: Sem Garbage Collector, sem classes/herança/polimorfismo dinâmico, sem propriedades mágicas, sem sobrecarga de operadores definida pelo usuário, sem generics arbitrários.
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

- `import "caminho/arquivo.nn";` resolve caminhos relativos ao arquivo atual com deduplicação automática.
- Biblioteca padrão em `std/`:
  - `std/core.nn`: `extern` básicos da libc (`printf`, `malloc`, `calloc`, `realloc`, `free`, `memcpy`, `memset`, `exit`), `PrintStr`, `PrintlnStr`, `Assert`.
  - `std/math.nn`: `Sqrt`, `Sqrtf`, `pow`, `sin`, `cos`, `tan`, `floor`, `ceil`, `Abs`, `Min`, `Max`, `Clamp`, `PI`.
  - `std/string.nn`: `StrStartsWith`, `StrEndsWith`, `StrIndexOf`, `StrContainsByte`, `StrConcat`.
  - `std/dl.nn` (composta por `std/dl/matrix.nn`, `std/dl/autograd.nn`, `std/dl/optim.nn`): `Matrix`, operações matriciais, motor `Autograd` (`Tape`, `Tensor`, `Backward`) e otimizadores (`SGDStep`, `Adam`, `AdamW`, `Lion`, `Muon`, `L-BFGS`).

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
