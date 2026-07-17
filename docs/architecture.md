# Arquitectura

## Objetivos

El motor debe poder vivir más tiempo que cualquiera de sus interfaces. Por eso
Flutter, el sistema de ventanas, el audio del host y el almacenamiento físico
son detalles externos. El núcleo trabaja con contratos y datos normalizados.

## Regla de dependencias

1. `api` no importa paquetes de `internal` ni tecnologías de interfaz.
2. Los subsistemas internos pueden usar los tipos estables de `api`.
3. Un subsistema interno no debe importar otro para reutilizar detalles; debe
   depender de una interfaz estrecha cuando exista colaboración real.
4. `internal/platform/<os>` contiene exclusivamente adaptadores del host.
5. Flutter se comunica con un futuro adaptador FFI; nunca importa conceptos
   internos del motor.

Estas reglas evitan dependencias circulares y permiten probar cada componente
con dobles simples.

## Límites principales

- `api.Engine`: fachada pública de ciclo de vida, entrada y salida.
- `emulator`: coordinación; no contiene presentación ni persistencia física.
- `jvm`, `cpu`, `bytecode`, `classloader`, `memory`, `scheduler`: componentes
  independientes del runtime Java futuro.
- `graphics`: produce una instantánea RGBA propiedad del consumidor.
- `audio`: produce PCM normalizado; el host decide cómo reproducirlo.
- `input`: traduce teclado, touch o gamepad a `api.VirtualKey`.
- `archive`: inspecciona contenido suministrado por el usuario sin ejecutarlo.
- `storage`, `resources`, `platform`: puertos para capacidades externas.
- `savestate`: serialización versionada, separada del almacenamiento.

## Pipeline gráfico

```text
Juego
  -> API Java ME
  -> Framebuffer
  -> Renderer
  -> Filters
  -> Scaling
  -> Frame RGBA8888
  -> Adaptador FFI
  -> Flutter
```

`renderer.Renderer`, `filters.Filter` y `scaling.Scaler` son estrategias
intercambiables. La primera implementación de escalado será nearest neighbor.
Algoritmos futuros (bilinear, EPX, Scale2x/3x, HQNx, xBR/xBRZ, scanlines, CRT y
LCD) no deben exigir cambios al consumidor.

## Concurrencia y propiedad

- No se introduce estado global mutable.
- El constructor futuro del motor recibirá todas sus dependencias.
- Las operaciones bloqueables aceptan `context.Context`.
- `api.Frame` y `api.AudioBuffer` son instantáneas cuya memoria pertenece al
  consumidor. Una implementación no deberá reutilizar esos slices después de
  retornarlos.
- La política concreta de concurrencia de `Engine` se fijará antes de su primera
  implementación y se documentará en la API.

## Errores

Los límites públicos retornan `api.Error`, que incluye un `ErrorCode` estable,
la operación y una causa compatible con `errors.Is`/`errors.As`. Los mensajes
humanos no deben usarse como protocolo entre Go y Flutter.

## Decisiones aplazadas intencionalmente

- Implementación de JVM e intérprete/JIT.
- Formato binario y versionado concreto de save states.
- Tecnología del puente Go–Flutter.
- Backend de audio y renderer de host.
- Modelo de perfiles de dispositivos Java ME.

Cada decisión transversal deberá registrarse como ADR antes de consolidarse.
