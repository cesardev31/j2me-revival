# j2me-revival

Emulador moderno y abierto de Java ME, con un motor independiente escrito en
Go y una interfaz prevista en Flutter.

> **Estado:** primera vertical de ejecución. El cargador, decodificador y un
> subconjunto incremental de la JVM ya ejecutan el arranque de un MIDlet hasta
> encontrar una API aún no implementada. LCDUI, audio y el renderizado del juego
> siguen en desarrollo.

## Propósito y alcance legal

`j2me-revival` busca preservar el acceso técnico a software clásico de Java ME.
El proyecto no distribuye juegos, ROMs, archivos JAR/JAD ni contenido protegido.
Cada usuario debe importar archivos que tenga derecho a utilizar.

## Principios

- Motor Go independiente de cualquier interfaz gráfica.
- Dependencias dirigidas hacia contratos pequeños y estables.
- Código de plataforma aislado detrás de adaptadores.
- Estado explícito, dependencias inyectadas y ausencia de variables globales.
- Componentes sustituibles y comprobables mediante pruebas unitarias.
- Compatibilidad inicial prevista para Linux, Android e iOS, extensible a
  Windows y macOS.

## Arquitectura

```text
Flutter u otra interfaz
          |
          v
       api.Engine                 contrato público estable
          |
          v
 internal/emulator               coordinación del motor
  |       |       |
 JVM    memoria  scheduler       subsistemas internos

Java ME API -> framebuffer -> renderer -> filters -> scaling -> RGBA -> UI
```

Flutter consume el motor mediante FFI: envía comandos, presenta frames RGBA y,
en Linux, conecta el PCM del motor con el adaptador de audio SDL. El puente se
mantiene como un adaptador y no forma parte del dominio del emulador.

## Estructura

```text
api/                    contratos y tipos públicos del motor
cmd/j2me-revival/       futuro host de escritorio del motor
internal/emulator/      JVM, CPU, bytecode, memoria y planificación
internal/graphics/      framebuffer, render, filtros y escalado
internal/audio/         contratos del motor de audio
internal/input/         teclado virtual Java ME
internal/archive/       futuros lectores JAR y JAD
internal/platform/      adaptadores específicos del sistema operativo
frontend/flutter/       aplicación Flutter y puente visual del emulador
docs/                   arquitectura, desarrollo y decisiones
test/                   fixtures y pruebas de integración futuras
```

Consulta [docs/architecture.md](docs/architecture.md) para las reglas de
dependencia y [docs/development.md](docs/development.md) para trabajar en el
repositorio.

## Requisitos

- Go 1.24 o superior.
- Linux: SDL2 y sus cabeceras de desarrollo para la vista previa (`sdl2`).
- Flutter estable para compilar la interfaz de escritorio.

## Comandos

```bash
make check
make build
```

`make check` aplica formato y ejecuta `go vet` y todas las pruebas.

La primera vertical funcional inspecciona un JAR suministrado por el usuario:

```bash
go run ./cmd/j2me-revival inspect "/ruta/al/juego.jar"
go run ./cmd/j2me-revival disasm "/ruta/al/juego.jar" startApp
go run ./cmd/j2me-revival verify "/ruta/al/juego.jar"
go run ./cmd/j2me-revival probe "/ruta/al/juego.jar"
go run ./cmd/j2me-revival compat "/ruta/al/juego.jar"
go run ./cmd/j2me-revival compat "/ruta/a/la/carpeta-de-juegos"
```

Los tres primeros comandos inspeccionan el paquete y su bytecode. `probe`
ejecuta constructor, `startApp` y el primer `Runnable` con un presupuesto
acotado, e informa con precisión la siguiente frontera no implementada.

`compat` no ejecuta los juegos: recorre todas las clases de uno o varios JAR,
extrae sus referencias a APIs CLDC, MIDP y Nokia, y las compara con el catálogo
real de métodos nativos del emulador. Devuelve la lista completa de enlaces
faltantes agrupada por juego, para implementar compatibilidad por familias y
usar el resultado como puerta de CI antes de las pruebas dinámicas.

En Linux puede comprobarse por separado la ruta pública RGBA -> SDL2:

```bash
go run ./cmd/j2me-preview
go run ./cmd/j2me-preview --duration 5s
go run ./cmd/j2me-preview --jar "/ruta/al/juego.jar"
```

Controles Linux actuales: flechas para dirección, `Enter` o espacio para Fire,
`F1/Q` y `F2/E` para las teclas suaves, números `0..9`, `*`, `#` y
`Backspace/Escape` para Clear. `--demo-input` envía Fire automáticamente y está
destinado únicamente a pruebas de humo.

Sin `--jar`, la ventana muestra un patrón diagnóstico animado. Con `--jar`,
inicia una sesión MIDlet reanudable, ejecuta slices cooperativos en segundo plano
y presenta cada framebuffer publicado por `flushGraphics()`. Ya se soportan
imágenes PNG/JPEG/GIF, imágenes mutables, sprites y primitivas geométricas; texto
y otras áreas de MIDP siguen incompletas. `audio/midi` se decodifica dentro del
motor a PCM estéreo S16 de 44,1 kHz y SDL únicamente lo reproduce. El
sintetizador MIDI inicial usa ondas simples; instrumentos General MIDI y efectos
más fieles quedan pendientes. SDL continúa siendo un adaptador reemplazable y
no forma parte del motor.

En Linux, el adaptador usa XWayland automáticamente cuando detecta una sesión
Wayland con `DISPLAY`, evitando fallos conocidos de plugins `libdecor`. Para
probar explícitamente el backend nativo puede usarse
`SDL_VIDEODRIVER=wayland`; cualquier elección explícita tiene prioridad.

La aplicación Flutter ofrece una biblioteca de JAR, una sesión de emulación
adaptable al tamaño de la ventana y una pantalla separada para reasignar todas
las teclas Java ME. En Linux se ejecuta desde su directorio así:

```bash
cd frontend/flutter
flutter run -d linux
```

Las asignaciones se guardan en
`$XDG_CONFIG_HOME/j2me-revival/keymap.json` (o en
`~/.config/j2me-revival/keymap.json`). La carpeta seleccionada y el catálogo
cacheado —incluidos manifiesto, icono y perfil de pantalla— se conservan en
`library.json` dentro del mismo directorio. El puente y `libj2me_ffi.so` se
compilan y empaquetan automáticamente con la aplicación.

## Configuración

La configuración del proceso se obtiene del entorno y se valida al iniciar.
Actualmente existe una sola opción:

```bash
J2ME_REVIVAL_LOG_LEVEL=info
```

Valores aceptados por Go `slog`: `debug`, `info`, `warn` y `error`.

## Contribuir

La API aún es experimental. Antes de añadir una implementación, mantén las
fronteras descritas en la documentación y acompaña el cambio con pruebas. Las
contribuciones no deben incluir juegos ni archivos `.jar` o `.jad`.

## Licencia

MIT. Consulta [LICENSE](LICENSE).
