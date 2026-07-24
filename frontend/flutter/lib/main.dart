import 'dart:async';
import 'dart:convert';
import 'dart:ffi' as ffi;
import 'dart:io';
import 'dart:ui' as ui;

import 'package:ffi/ffi.dart';
import 'package:file_selector/file_selector.dart';
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/services.dart';

typedef _OpenNative = ffi.Uint64 Function(ffi.Pointer<ffi.Char>);
typedef _OpenDart = int Function(ffi.Pointer<ffi.Char>);
typedef _OpenSizedNative = ffi.Uint64 Function(
  ffi.Pointer<ffi.Char>,
  ffi.Int,
  ffi.Int,
);
typedef _OpenSizedDart = int Function(ffi.Pointer<ffi.Char>, int, int);
typedef _StartNative = ffi.Int32 Function(ffi.Uint64);
typedef _StartDart = int Function(int);
typedef _FrameLatestNative = ffi.Int32 Function(
  ffi.Uint64,
  ffi.Uint64,
  ffi.Int32,
  ffi.Pointer<ffi.Uint8>,
  ffi.Uint64,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Uint64>,
);
typedef _FrameLatestDart = int Function(
  int,
  int,
  int,
  ffi.Pointer<ffi.Uint8>,
  int,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Int>,
  ffi.Pointer<ffi.Uint64>,
);
typedef _CloseNative = ffi.Int32 Function(ffi.Uint64);
typedef _CloseDart = int Function(int);
typedef _KeyNative = ffi.Int32 Function(ffi.Uint64, ffi.Int32, ffi.Int32);
typedef _KeyDart = int Function(int, int, int);
typedef _PointerNative = ffi.Int32 Function(
  ffi.Uint64,
  ffi.Int32,
  ffi.Int32,
  ffi.Int32,
);
typedef _PointerDart = int Function(int, int, int, int);
typedef _AudioAvailableNative = ffi.Int32 Function(ffi.Uint64);
typedef _AudioAvailableDart = int Function(int);
typedef _StateNative = ffi.Int32 Function(ffi.Uint64);
typedef _StateDart = int Function(int);
typedef _LastErrorNative = ffi.Int32 Function(
  ffi.Uint64,
  ffi.Pointer<ffi.Char>,
  ffi.Uint64,
);
typedef _LastErrorDart = int Function(int, ffi.Pointer<ffi.Char>, int);
typedef _InspectNative = ffi.Int32 Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Char>,
  ffi.Uint64,
);
typedef _InspectDart = int Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Char>,
  int,
);
typedef _IconNative = ffi.Int32 Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Uint8>,
  ffi.Uint64,
);
typedef _IconDart = int Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Uint8>,
  int,
);

class GameEntry {
  const GameEntry({
    required this.path,
    required this.name,
    this.vendor = '',
    this.version = '',
    this.icon,
    this.isValid = true,
    this.screenWidth = 240,
    this.screenHeight = 320,
    this.sourceSize = 0,
    this.modifiedMillis = 0,
  });

  final String path;
  final String name;
  final String vendor;
  final String version;
  final Uint8List? icon;
  final bool isValid;
  final int screenWidth;
  final int screenHeight;
  final int sourceSize;
  final int modifiedMillis;

  Map<String, dynamic> toJson() => {
        'path': path,
        'name': name,
        'vendor': vendor,
        'version': version,
        'icon': icon == null ? null : base64Encode(icon!),
        'isValid': isValid,
        'screenWidth': screenWidth,
        'screenHeight': screenHeight,
        'sourceSize': sourceSize,
        'modifiedMillis': modifiedMillis,
      };

  factory GameEntry.fromJson(Map<String, dynamic> json) {
    final encodedIcon = json['icon'] as String?;
    final path = json['path'] as String;
    var screenWidth = json['screenWidth'] as int? ?? 240;
    var screenHeight = json['screenHeight'] as int? ?? 320;
    final inferred = _inferDisplayProfile(path);
    if (screenWidth == 240 && screenHeight == 320 && inferred != (240, 320)) {
      screenWidth = inferred.$1;
      screenHeight = inferred.$2;
    }
    return GameEntry(
      path: path,
      name: json['name'] as String,
      vendor: json['vendor'] as String? ?? '',
      version: json['version'] as String? ?? '',
      icon: encodedIcon == null ? null : base64Decode(encodedIcon),
      isValid: json['isValid'] as bool? ?? true,
      screenWidth: screenWidth,
      screenHeight: screenHeight,
      sourceSize: json['sourceSize'] as int? ?? 0,
      modifiedMillis: json['modifiedMillis'] as int? ?? 0,
    );
  }
}

class EngineFrame {
  const EngineFrame({
    required this.width,
    required this.height,
    required this.stride,
    required this.sequence,
    required this.pixels,
  });

  final int width;
  final int height;
  final int stride;
  final int sequence;
  final Uint8List pixels;
}

class _NativeFrameBuffer {
  final width = calloc<ffi.Int>();
  final height = calloc<ffi.Int>();
  final stride = calloc<ffi.Int>();
  final sequence = calloc<ffi.Uint64>();
  ffi.Pointer<ffi.Uint8> pixels = ffi.nullptr;
  int capacity = 0;

  void ensureCapacity(int required) {
    if (required <= capacity) return;
    if (pixels != ffi.nullptr) calloc.free(pixels);
    pixels = calloc<ffi.Uint8>(required);
    capacity = required;
  }

  void dispose() {
    if (pixels != ffi.nullptr) calloc.free(pixels);
    calloc.free(width);
    calloc.free(height);
    calloc.free(stride);
    calloc.free(sequence);
    pixels = ffi.nullptr;
    capacity = 0;
  }
}

class EngineBridge {
  EngineBridge() {
    _library = _openLibrary();
    _open = _library.lookupFunction<_OpenNative, _OpenDart>('J2ME_Open');
    _openSized = _library
        .lookupFunction<_OpenSizedNative, _OpenSizedDart>('J2ME_OpenSized');
    _start = _library.lookupFunction<_StartNative, _StartDart>('J2ME_Start');
    _frameLatest =
        _library.lookupFunction<_FrameLatestNative, _FrameLatestDart>(
            'J2ME_FrameLatest');
    _close = _library.lookupFunction<_CloseNative, _CloseDart>('J2ME_Close');
    _key = _library.lookupFunction<_KeyNative, _KeyDart>('J2ME_Key');
    _pointer =
        _library.lookupFunction<_PointerNative, _PointerDart>('J2ME_Pointer');
    _audioAvailable =
        _library.lookupFunction<_AudioAvailableNative, _AudioAvailableDart>(
            'J2ME_AudioAvailable');
    _state = _library.lookupFunction<_StateNative, _StateDart>('J2ME_State');
    _lastError = _library
        .lookupFunction<_LastErrorNative, _LastErrorDart>('J2ME_LastError');
    _inspect =
        _library.lookupFunction<_InspectNative, _InspectDart>('J2ME_Inspect');
    _icon = _library.lookupFunction<_IconNative, _IconDart>('J2ME_Icon');
  }

  late final ffi.DynamicLibrary _library;
  late final _OpenDart _open;
  late final _OpenSizedDart _openSized;
  late final _StartDart _start;
  late final _FrameLatestDart _frameLatest;
  late final _CloseDart _close;
  late final _KeyDart _key;
  late final _PointerDart _pointer;
  late final _AudioAvailableDart _audioAvailable;
  late final _StateDart _state;
  late final _LastErrorDart _lastError;
  late final _InspectDart _inspect;
  late final _IconDart _icon;
  final Map<int, _NativeFrameBuffer> _videoBuffers = {};

  static ffi.DynamicLibrary _openLibrary() {
    if (!Platform.isLinux) {
      throw UnsupportedError('Esta compilación solo incluye el puente Linux.');
    }
    final executableDirectory = File(Platform.resolvedExecutable).parent.path;
    final candidates = <String>[
      '$executableDirectory/lib/libj2me_ffi.so',
      '${Directory.current.path}/libj2me_ffi.so',
    ];
    for (final candidate in candidates) {
      if (File(candidate).existsSync()) {
        return ffi.DynamicLibrary.open(candidate);
      }
    }
    throw StateError(
      'No se encontró libj2me_ffi.so. Rutas revisadas: '
      '${candidates.join(', ')}',
    );
  }

  int open(String path) => _withPath(path, (pointer) => _open(pointer));
  int openSized(String path, int width, int height) =>
      _withPath(path, (pointer) => _openSized(pointer, width, height));
  int start(int handle) => _start(handle);
  int close(int handle) {
    _videoBuffers.remove(handle)?.dispose();
    return _close(handle);
  }

  int key(int handle, int key, bool pressed) =>
      _key(handle, key, pressed ? 1 : 0);
  int pointer(int handle, int x, int y, int action) =>
      _pointer(handle, x, y, action);
  bool audioAvailable(int handle) => _audioAvailable(handle) == 1;
  int state(int handle) => _state(handle);

  String lastError(int handle) {
    final buffer = calloc<ffi.Char>(4096);
    try {
      final length = _lastError(handle, buffer, 4096);
      if (length <= 0) return '';
      return buffer.cast<Utf8>().toDartString();
    } finally {
      calloc.free(buffer);
    }
  }

  GameEntry inspectGame(String path) {
    return _withPath(path, (pathPointer) {
      final stat = File(path).statSync();
      final display = _inferDisplayProfile(path);
      final metadataLength = _inspect(pathPointer, ffi.nullptr, 0);
      if (metadataLength < 0) {
        throw const FormatException('El JAR no tiene un MIDlet válido.');
      }
      final metadataBuffer = calloc<ffi.Char>(metadataLength + 1);
      try {
        if (_inspect(pathPointer, metadataBuffer, metadataLength + 1) < 0) {
          throw const FormatException('No se pudo leer el manifiesto del JAR.');
        }
        final metadata = jsonDecode(
          metadataBuffer.cast<Utf8>().toDartString(),
        ) as Map<String, dynamic>;
        Uint8List? icon;
        final iconLength = _icon(pathPointer, ffi.nullptr, 0);
        if (iconLength > 0) {
          final iconBuffer = calloc<ffi.Uint8>(iconLength);
          try {
            if (_icon(pathPointer, iconBuffer, iconLength) >= 0) {
              icon = Uint8List.fromList(iconBuffer.asTypedList(iconLength));
            }
          } finally {
            calloc.free(iconBuffer);
          }
        }
        return GameEntry(
          path: path,
          name: (metadata['name'] as String?)?.trim().isNotEmpty == true
              ? metadata['name'] as String
              : _fileName(path),
          vendor: metadata['vendor'] as String? ?? '',
          version: metadata['version'] as String? ?? '',
          icon: icon,
          screenWidth: display.$1,
          screenHeight: display.$2,
          sourceSize: stat.size,
          modifiedMillis: stat.modified.millisecondsSinceEpoch,
        );
      } finally {
        calloc.free(metadataBuffer);
      }
    });
  }

  EngineFrame? frameIfNew(
    int handle,
    int previousSequence,
    bool hasPreviousFrame,
    int capacity,
  ) {
    final buffer = _videoBuffers.putIfAbsent(handle, _NativeFrameBuffer.new);
    buffer.ensureCapacity(capacity);
    final length = _frameLatest(
      handle,
      previousSequence,
      hasPreviousFrame ? 1 : 0,
      buffer.pixels,
      buffer.capacity,
      buffer.width,
      buffer.height,
      buffer.stride,
      buffer.sequence,
    );
    if (length == 0) return null;
    if (length == -2) {
      throw StateError('El framebuffer excede el perfil de pantalla activo.');
    }
    if (length < 0 || buffer.width.value <= 0 || buffer.height.value <= 0) {
      throw StateError('El motor no pudo copiar el frame más reciente.');
    }
    return EngineFrame(
      width: buffer.width.value,
      height: buffer.height.value,
      stride: buffer.stride.value,
      sequence: buffer.sequence.value,
      pixels: Uint8List.fromList(buffer.pixels.asTypedList(length)),
    );
  }

  T _withPath<T>(String path, T Function(ffi.Pointer<ffi.Char>) callback) {
    final pointer = path.toNativeUtf8();
    try {
      return callback(pointer.cast());
    } finally {
      calloc.free(pointer);
    }
  }
}

class GameLibraryPage extends StatefulWidget {
  const GameLibraryPage({super.key, this.configDirectory});

  final String? configDirectory;

  @override
  State<GameLibraryPage> createState() => _GameLibraryPageState();
}

enum _AppSection { library, emulator, controls }

class _ControlDefinition {
  const _ControlDefinition(this.virtualKey, this.label, this.defaultKey);

  final int virtualKey;
  final String label;
  final LogicalKeyboardKey defaultKey;
}

const _controls = <_ControlDefinition>[
  _ControlDefinition(13, 'Arriba', LogicalKeyboardKey.arrowUp),
  _ControlDefinition(14, 'Abajo', LogicalKeyboardKey.arrowDown),
  _ControlDefinition(15, 'Izquierda', LogicalKeyboardKey.arrowLeft),
  _ControlDefinition(16, 'Derecha', LogicalKeyboardKey.arrowRight),
  _ControlDefinition(17, 'Aceptar / disparar', LogicalKeyboardKey.enter),
  _ControlDefinition(18, 'Softkey izquierda', LogicalKeyboardKey.f1),
  _ControlDefinition(19, 'Softkey derecha', LogicalKeyboardKey.f2),
  _ControlDefinition(20, 'Atrás / borrar', LogicalKeyboardKey.escape),
  _ControlDefinition(1, 'Tecla 0', LogicalKeyboardKey.digit0),
  _ControlDefinition(2, 'Tecla 1', LogicalKeyboardKey.digit1),
  _ControlDefinition(3, 'Tecla 2', LogicalKeyboardKey.digit2),
  _ControlDefinition(4, 'Tecla 3', LogicalKeyboardKey.digit3),
  _ControlDefinition(5, 'Tecla 4', LogicalKeyboardKey.digit4),
  _ControlDefinition(6, 'Tecla 5', LogicalKeyboardKey.digit5),
  _ControlDefinition(7, 'Tecla 6', LogicalKeyboardKey.digit6),
  _ControlDefinition(8, 'Tecla 7', LogicalKeyboardKey.digit7),
  _ControlDefinition(9, 'Tecla 8', LogicalKeyboardKey.digit8),
  _ControlDefinition(10, 'Tecla 9', LogicalKeyboardKey.digit9),
  _ControlDefinition(11, 'Asterisco', LogicalKeyboardKey.numpadMultiply),
  _ControlDefinition(12, 'Numeral', LogicalKeyboardKey.keyR),
];

class _GameLibraryPageState extends State<GameLibraryPage>
    with SingleTickerProviderStateMixin {
  EngineBridge? _bridge;
  List<GameEntry> _games = const [];
  String? _directory;
  String _status = 'Selecciona la carpeta donde guardas tus juegos JAR.';
  bool _scanning = false;
  GameEntry? _selectedGame;
  int? _handle;
  ui.Image? _frameImage;
  late final Ticker _frameTicker;
  bool _decodingFrame = false;
  final Set<LogicalKeyboardKey> _pressedKeys = {};
  late Map<int, LogicalKeyboardKey> _bindings;
  _AppSection _section = _AppSection.library;
  int _frameWidth = 240;
  int _frameHeight = 320;
  int _frameSequence = 0;
  bool _audioAvailable = false;
  bool _capturingKey = false;

  @override
  void initState() {
    super.initState();
    _bindings = {
      for (final control in _controls) control.virtualKey: control.defaultKey,
    };
    HardwareKeyboard.instance.addHandler(_handleKeyboardEvent);
    _frameTicker = createTicker((_) => unawaited(_refreshFrame()));
    unawaited(_loadBindings());
    _restoreLibrary();
  }

  @override
  void dispose() {
    _frameTicker.dispose();
    _releaseAllKeys();
    if (_handle != null) {
      _bridge?.close(_handle!);
    }
    _frameImage?.dispose();
    HardwareKeyboard.instance.removeHandler(_handleKeyboardEvent);
    super.dispose();
  }

  bool _handleKeyboardEvent(KeyEvent event) {
    if (_capturingKey) return false;
    int? virtualKey;
    for (final entry in _bindings.entries) {
      if (entry.value == event.logicalKey) {
        virtualKey = entry.key;
        break;
      }
    }
    if (virtualKey == null || _handle == null) return false;

    if (event is KeyDownEvent && _pressedKeys.add(event.logicalKey)) {
      _sendKey(virtualKey, true);
    } else if (event is KeyUpEvent && _pressedKeys.remove(event.logicalKey)) {
      _sendKey(virtualKey, false);
    }
    return true;
  }

  void _sendKey(int key, bool pressed) {
    final handle = _handle;
    if (handle == null) return;
    if (_bridge!.key(handle, key, pressed) < 0 && mounted) {
      setState(() => _status = 'El juego rechazó la entrada del control.');
    }
  }

  void _sendPointer(int x, int y, int action) {
    final handle = _handle;
    if (handle == null) return;
    if (_bridge!.pointer(handle, x, y, action) < 0 && mounted) {
      setState(() => _status = 'El juego rechazó la entrada táctil.');
    }
  }

  String get _configRoot {
    if (widget.configDirectory != null) return widget.configDirectory!;
    final configRoot = Platform.environment['XDG_CONFIG_HOME'] ??
        '${Platform.environment['HOME'] ?? Directory.current.path}/.config';
    return '$configRoot/j2me-revival';
  }

  File get _bindingsFile => File('$_configRoot/keymap.json');
  File get _libraryFile => File('$_configRoot/library.json');

  void _restoreLibrary() {
    try {
      final file = _libraryFile;
      if (!file.existsSync()) return;
      final value = jsonDecode(file.readAsStringSync()) as Map<String, dynamic>;
      final directory = value['directory'] as String?;
      if (directory == null || !Directory(directory).existsSync()) return;
      final cachedGames = (value['games'] as List<dynamic>? ?? const [])
          .map((item) => GameEntry.fromJson(item as Map<String, dynamic>))
          .where((game) => File(game.path).existsSync())
          .toList(growable: false);
      _directory = directory;
      _games = cachedGames;
      _status = cachedGames.isEmpty
          ? 'Carpeta restaurada. Pulsa actualizar para buscar juegos.'
          : '${cachedGames.length} ${cachedGames.length == 1 ? 'juego restaurado' : 'juegos restaurados'}';
    } catch (error) {
      _status = 'No se pudo restaurar la biblioteca: $error';
    }
  }

  Future<void> _saveLibrary() async {
    if (_directory == null) return;
    final file = _libraryFile;
    await file.parent.create(recursive: true);
    await file.writeAsString(jsonEncode({
      'directory': _directory,
      'games': _games.map((game) => game.toJson()).toList(growable: false),
    }));
  }

  Future<void> _loadBindings() async {
    try {
      final file = _bindingsFile;
      if (!await file.exists()) return;
      final values =
          jsonDecode(await file.readAsString()) as Map<String, dynamic>;
      if (!mounted) return;
      setState(() {
        for (final entry in values.entries) {
          final virtualKey = int.tryParse(entry.key);
          final keyId = entry.value is int ? entry.value as int : null;
          if (virtualKey != null && keyId != null) {
            _bindings[virtualKey] = LogicalKeyboardKey(keyId);
          }
        }
      });
    } catch (_) {
      // A corrupt preferences file must never prevent the emulator from opening.
    }
  }

  Future<void> _saveBindings() async {
    final file = _bindingsFile;
    await file.parent.create(recursive: true);
    await file.writeAsString(jsonEncode({
      for (final entry in _bindings.entries)
        entry.key.toString(): entry.value.keyId,
    }));
  }

  Future<void> _remapControl(_ControlDefinition control) async {
    _releaseAllKeys();
    _capturingKey = true;
    final key = await showDialog<LogicalKeyboardKey>(
      context: context,
      barrierDismissible: true,
      builder: (context) => _KeyCaptureDialog(control: control),
    );
    _capturingKey = false;
    if (key == null || !mounted) return;
    setState(() {
      final previousKey = _bindings[control.virtualKey]!;
      int? collision;
      for (final entry in _bindings.entries) {
        if (entry.key != control.virtualKey && entry.value == key) {
          collision = entry.key;
          break;
        }
      }
      if (collision != null) _bindings[collision] = previousKey;
      _bindings[control.virtualKey] = key;
    });
    await _saveBindings();
  }

  Future<void> _resetBindings() async {
    setState(() {
      _bindings = {
        for (final control in _controls) control.virtualKey: control.defaultKey,
      };
    });
    await _saveBindings();
  }

  void _releaseAllKeys() {
    final pressed = List<LogicalKeyboardKey>.from(_pressedKeys);
    _pressedKeys.clear();
    for (final logicalKey in pressed) {
      for (final entry in _bindings.entries) {
        if (entry.value == logicalKey) _sendKey(entry.key, false);
      }
    }
  }

  Future<void> _chooseDirectory() async {
    final directory = await getDirectoryPath(
      confirmButtonText: 'Seleccionar carpeta',
    );
    if (directory == null || !mounted) return;
    await _scanDirectory(directory);
  }

  Future<void> _scanDirectory(String directoryPath) async {
    final cachedByPath = {for (final game in _games) game.path: game};
    setState(() {
      _directory = directoryPath;
      _games = const [];
      _scanning = true;
      _status = 'Buscando juegos…';
    });
    try {
      final bridge = _bridge ??= EngineBridge();
      final jarFiles = <File>[];
      await for (final entity in Directory(directoryPath).list(
        recursive: true,
        followLinks: false,
      )) {
        if (entity is File && entity.path.toLowerCase().endsWith('.jar')) {
          jarFiles.add(entity);
        }
      }
      jarFiles.sort((a, b) => a.path.compareTo(b.path));
      final games = <GameEntry>[];
      for (final file in jarFiles) {
        final stat = await file.stat();
        final cached = cachedByPath[file.path];
        if (cached != null &&
            cached.sourceSize == stat.size &&
            cached.modifiedMillis == stat.modified.millisecondsSinceEpoch) {
          games.add(cached);
          continue;
        }
        try {
          games.add(bridge.inspectGame(file.path));
        } catch (_) {
          final display = _inferDisplayProfile(file.path);
          games.add(
            GameEntry(
              path: file.path,
              name: _fileName(file.path),
              isValid: false,
              screenWidth: display.$1,
              screenHeight: display.$2,
              sourceSize: stat.size,
              modifiedMillis: stat.modified.millisecondsSinceEpoch,
            ),
          );
        }
        await Future<void>.delayed(Duration.zero);
      }
      if (!mounted) return;
      setState(() {
        _games = games;
        _status = games.isEmpty
            ? 'No se encontraron archivos JAR en esta carpeta.'
            : '${games.length} ${games.length == 1 ? 'juego encontrado' : 'juegos encontrados'}';
      });
      await _saveLibrary();
    } catch (error) {
      if (!mounted) return;
      setState(() => _status = 'No se pudo escanear la carpeta: $error');
    } finally {
      if (mounted) setState(() => _scanning = false);
    }
  }

  Future<void> _play(GameEntry game) async {
    if (!game.isValid) {
      setState(() => _status = '${game.name} no contiene un MIDlet válido.');
      return;
    }
    _frameTicker.stop();
    _releaseAllKeys();
    if (_handle != null) {
      _bridge?.close(_handle!);
      _handle = null;
    }
    try {
      final bridge = _bridge ??= EngineBridge();
      final handle =
          bridge.openSized(game.path, game.screenWidth, game.screenHeight);
      if (handle == 0) throw StateError('El motor no pudo abrir el JAR.');
      if (bridge.start(handle) < 0) {
        bridge.close(handle);
        throw StateError('El motor no pudo iniciar el MIDlet.');
      }
      setState(() {
        _handle = handle;
        _selectedGame = game;
        _frameImage?.dispose();
        _frameImage = null;
        _frameWidth = game.screenWidth;
        _frameHeight = game.screenHeight;
        _frameSequence = 0;
        _audioAvailable = bridge.audioAvailable(handle);
        _section = _AppSection.emulator;
        _status = 'Ejecutando ${game.name}';
      });
      await _refreshFrame();
      _frameTicker.start();
    } catch (error) {
      if (mounted) setState(() => _status = 'Error al iniciar: $error');
    }
  }

  Future<void> _refreshFrame() async {
    if (_handle == null || _decodingFrame) return;
    _decodingFrame = true;
    try {
      final handle = _handle!;
      if (_bridge!.state(handle) == 4) {
        _frameTicker.stop();
        final error = _bridge!.lastError(handle);
        if (mounted) {
          setState(() => _status = error.isEmpty
              ? 'El motor detuvo la ejecución.'
              : 'Frontera de ejecución: $error');
        }
        return;
      }
      final frame = _bridge!.frameIfNew(
        handle,
        _frameSequence,
        _frameImage != null,
        _frameWidth * _frameHeight * 4,
      );
      if (frame == null) return;
      final completer = Completer<ui.Image>();
      ui.decodeImageFromPixels(
        frame.pixels,
        frame.width,
        frame.height,
        ui.PixelFormat.rgba8888,
        completer.complete,
      );
      final nextImage = await completer.future;
      if (!mounted) {
        nextImage.dispose();
        return;
      }
      setState(() {
        _frameImage?.dispose();
        _frameImage = nextImage;
        _frameWidth = frame.width;
        _frameHeight = frame.height;
        _frameSequence = frame.sequence;
      });
    } catch (error) {
      _frameTicker.stop();
      if (mounted) setState(() => _status = 'Error de video: $error');
    } finally {
      _decodingFrame = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Row(
          children: [
            const Icon(Icons.phone_android_rounded),
            const SizedBox(width: 10),
            const Text('J2ME Revival'),
            if (_selectedGame != null) ...[
              const SizedBox(width: 12),
              Text(
                '• ${_selectedGame!.name}',
                style: Theme.of(context).textTheme.bodyMedium,
              ),
            ],
          ],
        ),
      ),
      body: SafeArea(
        child: LayoutBuilder(
          builder: (context, constraints) {
            final compact = constraints.maxWidth < 760;
            final content = _buildSection();
            if (compact) {
              return Column(
                children: [
                  Expanded(child: content),
                  NavigationBar(
                    selectedIndex: _section.index,
                    onDestinationSelected: (value) =>
                        setState(() => _section = _AppSection.values[value]),
                    destinations: const [
                      NavigationDestination(
                        icon: Icon(Icons.grid_view_rounded),
                        label: 'Biblioteca',
                      ),
                      NavigationDestination(
                        icon: Icon(Icons.smartphone_rounded),
                        label: 'Emulador',
                      ),
                      NavigationDestination(
                        icon: Icon(Icons.keyboard_rounded),
                        label: 'Controles',
                      ),
                    ],
                  ),
                ],
              );
            }
            return Row(
              children: [
                NavigationRail(
                  selectedIndex: _section.index,
                  labelType: NavigationRailLabelType.all,
                  onDestinationSelected: (value) =>
                      setState(() => _section = _AppSection.values[value]),
                  destinations: const [
                    NavigationRailDestination(
                      icon: Icon(Icons.grid_view_rounded),
                      label: Text('Biblioteca'),
                    ),
                    NavigationRailDestination(
                      icon: Icon(Icons.smartphone_rounded),
                      label: Text('Emulador'),
                    ),
                    NavigationRailDestination(
                      icon: Icon(Icons.keyboard_rounded),
                      label: Text('Controles'),
                    ),
                  ],
                ),
                const VerticalDivider(width: 1),
                Expanded(child: content),
              ],
            );
          },
        ),
      ),
    );
  }

  Widget _buildSection() {
    switch (_section) {
      case _AppSection.library:
        return Padding(
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _LibraryHeader(
                directory: _directory,
                status: _status,
                scanning: _scanning,
                onChooseDirectory: _chooseDirectory,
                onRescan: _directory == null
                    ? null
                    : () => _scanDirectory(_directory!),
              ),
              const SizedBox(height: 18),
              Expanded(
                child: _GameGrid(
                  games: _games,
                  scanning: _scanning,
                  onPlay: _play,
                ),
              ),
            ],
          ),
        );
      case _AppSection.emulator:
        return _EmulatorWorkspace(
          game: _selectedGame,
          image: _frameImage,
          frameWidth: _frameWidth,
          frameHeight: _frameHeight,
          frameSequence: _frameSequence,
          audioAvailable: _audioAvailable,
          status: _status,
          onKeyChanged: _sendKey,
          onPointerChanged: _sendPointer,
          onOpenLibrary: () => setState(() => _section = _AppSection.library),
        );
      case _AppSection.controls:
        return _ControlsPage(
          bindings: _bindings,
          onRemap: _remapControl,
          onReset: _resetBindings,
        );
    }
  }
}

class _LibraryHeader extends StatelessWidget {
  const _LibraryHeader({
    required this.directory,
    required this.status,
    required this.scanning,
    required this.onChooseDirectory,
    required this.onRescan,
  });

  final String? directory;
  final String status;
  final bool scanning;
  final VoidCallback onChooseDirectory;
  final VoidCallback? onRescan;

  @override
  Widget build(BuildContext context) {
    return Card(
      margin: EdgeInsets.zero,
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Row(
          children: [
            Container(
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: Theme.of(context).colorScheme.primaryContainer,
                borderRadius: BorderRadius.circular(14),
              ),
              child: const Icon(Icons.folder_copy_rounded, size: 28),
            ),
            const SizedBox(width: 16),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    directory ?? 'Tu biblioteca de juegos',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  const SizedBox(height: 4),
                  Text(status, maxLines: 2, overflow: TextOverflow.ellipsis),
                ],
              ),
            ),
            if (scanning)
              const Padding(
                padding: EdgeInsets.symmetric(horizontal: 18),
                child: SizedBox.square(
                  dimension: 24,
                  child: CircularProgressIndicator(strokeWidth: 2.5),
                ),
              ),
            if (onRescan != null)
              IconButton(
                tooltip: 'Volver a escanear',
                onPressed: scanning ? null : onRescan,
                icon: const Icon(Icons.refresh_rounded),
              ),
            const SizedBox(width: 8),
            FilledButton.icon(
              onPressed: scanning ? null : onChooseDirectory,
              icon: const Icon(Icons.folder_open_rounded),
              label: const Text('Elegir carpeta'),
            ),
          ],
        ),
      ),
    );
  }
}

class _GameGrid extends StatelessWidget {
  const _GameGrid({
    required this.games,
    required this.scanning,
    required this.onPlay,
  });

  final List<GameEntry> games;
  final bool scanning;
  final ValueChanged<GameEntry> onPlay;

  @override
  Widget build(BuildContext context) {
    if (games.isEmpty) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              scanning ? Icons.radar_rounded : Icons.sports_esports_rounded,
              size: 84,
              color: Theme.of(context).colorScheme.outline,
            ),
            const SizedBox(height: 14),
            Text(
              scanning ? 'Leyendo tus juegos…' : 'Aún no hay juegos',
              style: Theme.of(context).textTheme.titleLarge,
            ),
          ],
        ),
      );
    }
    return GridView.builder(
      gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
        maxCrossAxisExtent: 190,
        mainAxisExtent: 236,
        mainAxisSpacing: 14,
        crossAxisSpacing: 14,
      ),
      itemCount: games.length,
      itemBuilder: (context, index) {
        final game = games[index];
        return Card(
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: () => onPlay(game),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Expanded(child: _GameArtwork(game: game)),
                  const SizedBox(height: 12),
                  Text(
                    game.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleSmall,
                  ),
                  const SizedBox(height: 3),
                  Text(
                    game.isValid
                        ? [
                            game.vendor,
                            game.version,
                          ].where((value) => value.isNotEmpty).join(' · ')
                        : 'JAR no compatible',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.bodySmall?.copyWith(
                          color: game.isValid
                              ? null
                              : Theme.of(context).colorScheme.error,
                        ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

class _GameArtwork extends StatelessWidget {
  const _GameArtwork({required this.game});

  final GameEntry game;

  @override
  Widget build(BuildContext context) {
    final fallback = Container(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Theme.of(context).colorScheme.primaryContainer,
            Theme.of(context).colorScheme.secondaryContainer,
          ],
        ),
        borderRadius: BorderRadius.circular(16),
      ),
      child: Icon(
        game.isValid ? Icons.videogame_asset_rounded : Icons.warning_rounded,
        size: 52,
      ),
    );
    if (game.icon == null) return fallback;
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Colors.black26,
        borderRadius: BorderRadius.circular(16),
      ),
      child: Image.memory(
        game.icon!,
        fit: BoxFit.contain,
        filterQuality: FilterQuality.none,
        errorBuilder: (_, __, ___) => fallback,
      ),
    );
  }
}

class _EmulatorWorkspace extends StatelessWidget {
  const _EmulatorWorkspace({
    required this.game,
    required this.image,
    required this.frameWidth,
    required this.frameHeight,
    required this.frameSequence,
    required this.audioAvailable,
    required this.status,
    required this.onKeyChanged,
    required this.onPointerChanged,
    required this.onOpenLibrary,
  });

  final GameEntry? game;
  final ui.Image? image;
  final int frameWidth;
  final int frameHeight;
  final int frameSequence;
  final bool audioAvailable;
  final String status;
  final void Function(int key, bool pressed) onKeyChanged;
  final void Function(int x, int y, int action) onPointerChanged;
  final VoidCallback onOpenLibrary;

  @override
  Widget build(BuildContext context) {
    if (game == null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(Icons.smartphone_rounded, size: 88),
            const SizedBox(height: 16),
            Text('Ningún juego en ejecución',
                style: Theme.of(context).textTheme.headlineSmall),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: onOpenLibrary,
              icon: const Icon(Icons.grid_view_rounded),
              label: const Text('Abrir biblioteca'),
            ),
          ],
        ),
      );
    }
    return LayoutBuilder(
      builder: (context, constraints) {
        final horizontal = constraints.maxWidth >= 820;
        final screen = _DeviceScreen(
          image: image,
          width: frameWidth,
          height: frameHeight,
          onPointerChanged: onPointerChanged,
        );
        final controls = _GameControls(onKeyChanged: onKeyChanged);
        final header = _SessionHeader(
          game: game!,
          width: frameWidth,
          height: frameHeight,
          sequence: frameSequence,
          audioAvailable: audioAvailable,
          status: status,
        );
        if (horizontal) {
          return Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              children: [
                header,
                const SizedBox(height: 16),
                Expanded(
                  child: Row(
                    children: [
                      Expanded(child: screen),
                      const SizedBox(width: 20),
                      SizedBox(width: 300, child: controls),
                    ],
                  ),
                ),
              ],
            ),
          );
        }
        return SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: Column(
            children: [
              header,
              const SizedBox(height: 16),
              SizedBox(height: constraints.maxHeight * .62, child: screen),
              const SizedBox(height: 16),
              controls,
            ],
          ),
        );
      },
    );
  }
}

class _SessionHeader extends StatelessWidget {
  const _SessionHeader({
    required this.game,
    required this.width,
    required this.height,
    required this.sequence,
    required this.audioAvailable,
    required this.status,
  });

  final GameEntry game;
  final int width;
  final int height;
  final int sequence;
  final bool audioAvailable;
  final String status;

  @override
  Widget build(BuildContext context) {
    return Card(
      margin: EdgeInsets.zero,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
        child: Row(
          children: [
            if (game.icon != null)
              Image.memory(game.icon!,
                  width: 42, height: 42, fit: BoxFit.contain),
            if (game.icon != null) const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(game.name,
                      style: Theme.of(context).textTheme.titleMedium),
                  Text('$width × $height  •  frame $sequence',
                      style: Theme.of(context).textTheme.bodySmall),
                  if (status.startsWith('Frontera') ||
                      status.startsWith('Error'))
                    Text(
                      status,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: Theme.of(context).textTheme.bodySmall?.copyWith(
                            color: Theme.of(context).colorScheme.error,
                          ),
                    ),
                ],
              ),
            ),
            Icon(audioAvailable
                ? Icons.volume_up_rounded
                : Icons.volume_off_rounded),
            const SizedBox(width: 8),
            Text(audioAvailable ? 'Audio activo' : 'Audio no disponible'),
          ],
        ),
      ),
    );
  }
}

class _DeviceScreen extends StatelessWidget {
  const _DeviceScreen({
    required this.image,
    required this.width,
    required this.height,
    required this.onPointerChanged,
  });

  final ui.Image? image;
  final int width;
  final int height;
  final void Function(int x, int y, int action) onPointerChanged;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          color: const Color(0xFF292631),
          borderRadius: BorderRadius.circular(28),
          border: Border.all(color: Colors.white12),
          boxShadow: const [BoxShadow(color: Colors.black45, blurRadius: 28)],
        ),
        child: AspectRatio(
          aspectRatio: width / height,
          child: LayoutBuilder(
            builder: (context, constraints) {
              void send(PointerEvent event, int action) {
                final x =
                    (event.localPosition.dx * width / constraints.maxWidth)
                        .floor()
                        .clamp(0, width - 1)
                        .toInt();
                final y =
                    (event.localPosition.dy * height / constraints.maxHeight)
                        .floor()
                        .clamp(0, height - 1)
                        .toInt();
                onPointerChanged(x, y, action);
              }

              return ClipRRect(
                borderRadius: BorderRadius.circular(14),
                child: Listener(
                  behavior: HitTestBehavior.opaque,
                  onPointerDown: (event) => send(event, 0),
                  onPointerMove: (event) => send(event, 1),
                  onPointerUp: (event) => send(event, 2),
                  onPointerCancel: (event) => send(event, 2),
                  child: ColoredBox(
                    color: Colors.black,
                    child: image == null
                        ? const Center(child: CircularProgressIndicator())
                        : CustomPaint(painter: _FramePainter(image!)),
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}

class _GameControls extends StatelessWidget {
  const _GameControls({required this.onKeyChanged});

  final void Function(int key, bool pressed) onKeyChanged;

  @override
  Widget build(BuildContext context) {
    Widget key(
        {String? label,
        IconData? icon,
        required int code,
        bool strong = false}) {
      return _J2MEKeyButton(
        label: label,
        icon: icon,
        virtualKey: code,
        emphasized: strong,
        onChanged: onKeyChanged,
      );
    }

    return Card(
      margin: EdgeInsets.zero,
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text('Controles del teléfono',
                style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 16),
            Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
              key(label: 'S1', code: 18),
              key(label: 'BORRAR', code: 20),
              key(label: 'S2', code: 19),
            ]),
            const SizedBox(height: 12),
            key(icon: Icons.keyboard_arrow_up_rounded, code: 13),
            Row(mainAxisAlignment: MainAxisAlignment.center, children: [
              key(icon: Icons.keyboard_arrow_left_rounded, code: 15),
              const SizedBox(width: 10),
              key(label: 'OK', code: 17, strong: true),
              const SizedBox(width: 10),
              key(icon: Icons.keyboard_arrow_right_rounded, code: 16),
            ]),
            key(icon: Icons.keyboard_arrow_down_rounded, code: 14),
            const SizedBox(height: 12),
            Text(
                'El teclado funciona en toda la ventana, incluso después de hacer clic.',
                textAlign: TextAlign.center,
                style: Theme.of(context).textTheme.bodySmall),
          ],
        ),
      ),
    );
  }
}

class _ControlsPage extends StatelessWidget {
  const _ControlsPage(
      {required this.bindings, required this.onRemap, required this.onReset});

  final Map<int, LogicalKeyboardKey> bindings;
  final ValueChanged<_ControlDefinition> onRemap;
  final VoidCallback onReset;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(children: [
            Expanded(
                child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                  Text('Asignación del teclado',
                      style: Theme.of(context).textTheme.headlineSmall),
                  const SizedBox(height: 4),
                  const Text(
                      'Pulsa una asignación y luego la tecla física que quieras usar.'),
                ])),
            OutlinedButton.icon(
                onPressed: onReset,
                icon: const Icon(Icons.restart_alt_rounded),
                label: const Text('Restaurar')),
          ]),
          const SizedBox(height: 18),
          Expanded(
            child: GridView.builder(
              gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
                maxCrossAxisExtent: 360,
                mainAxisExtent: 74,
                mainAxisSpacing: 10,
                crossAxisSpacing: 10,
              ),
              itemCount: _controls.length,
              itemBuilder: (context, index) {
                final control = _controls[index];
                final key = bindings[control.virtualKey] ?? control.defaultKey;
                return Card(
                  margin: EdgeInsets.zero,
                  child: ListTile(
                    title: Text(control.label),
                    trailing: FilledButton.tonal(
                      onPressed: () => onRemap(control),
                      child: Text(_keyLabel(key)),
                    ),
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _KeyCaptureDialog extends StatefulWidget {
  const _KeyCaptureDialog({required this.control});
  final _ControlDefinition control;

  @override
  State<_KeyCaptureDialog> createState() => _KeyCaptureDialogState();
}

class _KeyCaptureDialogState extends State<_KeyCaptureDialog> {
  final FocusNode _focus = FocusNode();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _focus.requestFocus());
  }

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return KeyboardListener(
      focusNode: _focus,
      onKeyEvent: (event) {
        if (event is KeyDownEvent) Navigator.of(context).pop(event.logicalKey);
      },
      child: AlertDialog(
        icon: const Icon(Icons.keyboard_rounded, size: 38),
        title: Text('Asignar ${widget.control.label}'),
        content: const Text('Pulsa ahora la tecla que quieres usar.'),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Cancelar'))
        ],
      ),
    );
  }
}

String _keyLabel(LogicalKeyboardKey key) {
  if (key.keyLabel.isNotEmpty) return key.keyLabel;
  return key.debugName ?? 'Tecla ${key.keyId}';
}

class _J2MEKeyButton extends StatefulWidget {
  const _J2MEKeyButton({
    this.label,
    this.icon,
    required this.virtualKey,
    required this.onChanged,
    this.emphasized = false,
  }) : assert(label != null || icon != null);

  final String? label;
  final IconData? icon;
  final int virtualKey;
  final void Function(int key, bool pressed) onChanged;
  final bool emphasized;

  @override
  State<_J2MEKeyButton> createState() => _J2MEKeyButtonState();
}

class _J2MEKeyButtonState extends State<_J2MEKeyButton> {
  bool _pressed = false;

  void _setPressed(bool pressed) {
    if (_pressed == pressed) return;
    setState(() => _pressed = pressed);
    widget.onChanged(widget.virtualKey, pressed);
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final button = AnimatedContainer(
      duration: const Duration(milliseconds: 70),
      width: 52,
      height: 42,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: _pressed
            ? colors.primary
            : widget.emphasized
                ? colors.primaryContainer
                : colors.surfaceContainerHighest,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: colors.outlineVariant),
      ),
      child: widget.icon == null
          ? Text(
              widget.label!,
              style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12),
            )
          : Icon(widget.icon, size: 25),
    );
    return Tooltip(
      message: widget.label ?? '',
      child: Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: (_) => _setPressed(true),
        onPointerUp: (_) => _setPressed(false),
        onPointerCancel: (_) => _setPressed(false),
        child: button,
      ),
    );
  }
}

class _FramePainter extends CustomPainter {
  const _FramePainter(this.image);

  final ui.Image image;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.drawImageRect(
      image,
      Rect.fromLTWH(0, 0, image.width.toDouble(), image.height.toDouble()),
      Offset.zero & size,
      Paint()..filterQuality = FilterQuality.none,
    );
  }

  @override
  bool shouldRepaint(_FramePainter oldDelegate) => oldDelegate.image != image;
}

String _fileName(String path) {
  final name = path.replaceAll('\\', '/').split('/').last;
  return name.toLowerCase().endsWith('.jar')
      ? name.substring(0, name.length - 4)
      : name;
}

(int, int) _inferDisplayProfile(String path) {
  final normalized = path.toLowerCase().replaceAll('-', '_');
  final explicit = RegExp(r'(\d{2,4})x(\d{2,4})').firstMatch(normalized);
  if (explicit != null) {
    return (int.parse(explicit.group(1)!), int.parse(explicit.group(2)!));
  }
  if (normalized.contains('5800')) return (640, 360);
  return (240, 320);
}

void main() {
  runApp(
    MaterialApp(
      debugShowCheckedModeBanner: false,
      title: 'J2ME Revival',
      themeMode: ThemeMode.dark,
      darkTheme: ThemeData(
        brightness: Brightness.dark,
        useMaterial3: true,
        colorSchemeSeed: const Color(0xFF8B5CF6),
        scaffoldBackgroundColor: const Color(0xFF0F0E14),
        cardTheme: const CardThemeData(
          color: Color(0xFF1A1822),
          elevation: 0,
        ),
      ),
      home: const GameLibraryPage(),
    ),
  );
}
