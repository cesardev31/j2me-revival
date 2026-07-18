# Hoja de ruta

## Fase 1 — arquitectura (actual)

- Contratos públicos y límites internos.
- Configuración, logging, errores y tooling.
- Documentación de dependencia y estructura de pruebas.

## Fases siguientes

1. Inspeccionar JAR/JAD y validar manifiestos sin ejecutar contenido (JAR listo).
2. Diseñar perfiles de dispositivo, modelo de memoria y ciclo de ejecución.
3. Implementar class loading y subconjuntos incrementales de la JVM (classloader,
   intérprete, heap, arrays, campos, call stack e inicialización de clases listos;
   recursos, streams, threads cooperativos y excepciones nativas iniciales listos;
   RMS y librerías MIDP en expansión).
4. Crear framebuffer y nearest-neighbor con pruebas de imagen deterministas.
5. Añadir entrada virtual, audio y persistencia.
6. Construir el adaptador FFI y la interfaz Flutter.
7. Ampliar compatibilidad, filtros y plataformas con pruebas de regresión.

Cada fase debe entregar una vertical pequeña y comprobable; esta lista no fija
la implementación técnica de decisiones que aún requieren investigación.
