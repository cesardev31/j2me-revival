# Aplicación Flutter

Este directorio está reservado para la interfaz multiplataforma. No se ha
ejecutado `flutter create` en la fase de arquitectura para evitar generar código
sin haber definido antes el contrato FFI.

La aplicación será responsable de selección de archivos, navegación,
preferencias y presentación. No interpretará Java ME, no procesará gráficos del
juego y no incluirá JAR/JAD. Consumirá frames RGBA y audio PCM producidos por Go.
