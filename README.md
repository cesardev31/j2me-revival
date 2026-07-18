# j2me-revival

Emulador moderno y abierto de Java ME, con un motor independiente escrito en
Go y una interfaz prevista en Flutter.

> **Estado:** fase de arquitectura. La JVM, el intérprete de bytecode, el audio
> y el renderizado aún no están implementados; el proyecto todavía no ejecuta
> juegos.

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

Flutter será un consumidor del motor: únicamente enviará comandos y mostrará
frames RGBA o reproducirá buffers PCM. El puente FFI se implementará como un
adaptador y no formará parte del dominio del emulador.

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
frontend/flutter_app/   ubicación reservada para la aplicación Flutter
docs/                   arquitectura, desarrollo y decisiones
test/                   fixtures y pruebas de integración futuras
```

Consulta [docs/architecture.md](docs/architecture.md) para las reglas de
dependencia y [docs/development.md](docs/development.md) para trabajar en el
repositorio.

## Requisitos

- Go 1.24 o superior.
- Flutter estable (solo cuando comience el frontend).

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
```

Estos comandos validan el paquete, cargan la clase MIDlet y permiten inspeccionar
su bytecode con el decodificador propio. Todavía no ejecutan instrucciones.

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
