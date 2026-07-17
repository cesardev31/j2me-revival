# Desarrollo

## Flujo local

```bash
make fmt
make test
make vet
make build
```

O ejecuta todo con `make check`.

## Convenciones

- Añade implementaciones únicamente cuando exista un contrato y un caso de uso.
- Prefiere composición e interfaces pequeñas definidas cerca del consumidor.
- No uses singletons ni variables globales mutables.
- Mantén el código específico del host dentro de `internal/platform` o del
  adaptador de frontend correspondiente.
- No registres archivos `.jar`, `.jad`, ROMs, partidas ni artefactos generados.
- Las pruebas unitarias viven junto al paquete; `test/` se reserva para fixtures
  y escenarios de integración que crucen límites.

## Configuración

Copia `.env.example` solo como referencia. La biblioteca estándar no carga
archivos `.env`; el entorno de ejecución debe exportar esas variables.

## Cambiar la ruta del módulo

La ruta provisional es `github.com/j2me-revival/j2me-revival`. Cuando exista la
organización definitiva, actualiza `go.mod` y los imports mediante:

```bash
go mod edit -module=<ruta-definitiva>
go fmt ./...
```
