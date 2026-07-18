import 'dart:ffi';
import 'dart:typed_data';

import 'package:ffi/ffi.dart';

enum EngineState { idle, loaded, running, paused, stopped, shutdown }

enum VirtualKey {
  unknown(0), key0(1), key1(2), key2(3), key3(4), key4(5), key5(6),
  key6(7), key7(8), key8(9), key9(10), star(11), pound(12), up(13),
  down(14), left(15), right(16), fire(17), soft1(18), soft2(19), clear(20);

  const VirtualKey(this.value);
  final int value;
}

class EngineFrame {
  const EngineFrame({required this.width, required this.height, required this.stride, required this.sequence, required this.pixels});
  final int width;
  final int height;
  final int stride;
  final int sequence;
  final Uint8List pixels;
}

typedef _CreateNative = Uint64 Function();
typedef _CreateDart = int Function();
typedef _DestroyNative = Void Function(Uint64);
typedef _DestroyDart = void Function(int);
typedef _PathNative = Int Function(Uint64, Pointer<Utf8>);
typedef _PathDart = int Function(int, Pointer<Utf8>);
typedef _CommandNative = Int Function(Uint64);
typedef _CommandDart = int Function(int);
typedef _KeyNative = Int Function(Uint64, Int, Int);
typedef _KeyDart = int Function(int, int, int);
typedef _CopyFrameNative = Int Function(Uint64, Pointer<Uint8>, Int, Pointer<Int>, Pointer<Int>, Pointer<Int>, Pointer<Uint64>);
typedef _CopyFrameDart = int Function(int, Pointer<Uint8>, int, Pointer<Int>, Pointer<Int>, Pointer<Int>, Pointer<Uint64>);
typedef _StringNative = Int Function(Uint64, Pointer<Utf8>, Int);
typedef _StringDart = int Function(int, Pointer<Utf8>, int);

class EngineBridge {
  EngineBridge._(DynamicLibrary library)
      : _create = library.lookupFunction<_CreateNative, _CreateDart>('j2me_create'),
        _destroy = library.lookupFunction<_DestroyNative, _DestroyDart>('j2me_destroy'),
        _loadPath = library.lookupFunction<_PathNative, _PathDart>('j2me_load_path'),
        _start = library.lookupFunction<_CommandNative, _CommandDart>('j2me_start'),
        _pause = library.lookupFunction<_CommandNative, _CommandDart>('j2me_pause'),
        _resume = library.lookupFunction<_CommandNative, _CommandDart>('j2me_resume'),
        _stop = library.lookupFunction<_CommandNative, _CommandDart>('j2me_stop'),
        _reset = library.lookupFunction<_CommandNative, _CommandDart>('j2me_reset'),
        _state = library.lookupFunction<_CommandNative, _CommandDart>('j2me_state'),
        _key = library.lookupFunction<_KeyNative, _KeyDart>('j2me_key'),
        _copyFrame = library.lookupFunction<_CopyFrameNative, _CopyFrameDart>('j2me_copy_frame'),
        _gameName = library.lookupFunction<_StringNative, _StringDart>('j2me_game_name'),
        _lastError = library.lookupFunction<_StringNative, _StringDart>('j2me_last_error') {
    _handle = _create();
    if (_handle == 0) throw StateError('No se pudo crear el motor');
  }

  factory EngineBridge.open() => EngineBridge._(DynamicLibrary.open('libj2me_revival.so'));

  final _CreateDart _create;
  final _DestroyDart _destroy;
  final _PathDart _loadPath;
  final _CommandDart _start;
  final _CommandDart _pause;
  final _CommandDart _resume;
  final _CommandDart _stop;
  final _CommandDart _reset;
  final _CommandDart _state;
  final _KeyDart _key;
  final _CopyFrameDart _copyFrame;
  final _StringDart _gameName;
  final _StringDart _lastError;
  late final int _handle;
  Pointer<Uint8> _frameBuffer = nullptr;
  int _frameCapacity = 0;
  bool _disposed = false;

  EngineState get state {
    final value = _state(_handle);
    return value >= 0 && value < EngineState.values.length ? EngineState.values[value] : EngineState.stopped;
  }

  String get gameName => _readString(_gameName);
  String get lastError => _readString(_lastError);

  void loadAndStart(String path) {
    final nativePath = path.toNativeUtf8();
    try {
      _check(_loadPath(_handle, nativePath));
      _check(_start(_handle));
    } finally {
      malloc.free(nativePath);
    }
  }

  void pause() => _check(_pause(_handle));
  void resume() => _check(_resume(_handle));
  void stop() => _check(_stop(_handle));
  void reset() => _check(_reset(_handle));
  void key(VirtualKey key, {required bool pressed}) => _check(_key(_handle, key.value, pressed ? 1 : 0));

  EngineFrame? copyFrame() {
    final width = calloc<Int>();
    final height = calloc<Int>();
    final stride = calloc<Int>();
    final sequence = calloc<Uint64>();
    try {
      var size = _copyFrame(_handle, _frameBuffer, _frameCapacity, width, height, stride, sequence);
      if (size < 0) return null;
      if (size > _frameCapacity) {
        if (_frameBuffer != nullptr) calloc.free(_frameBuffer);
        _frameBuffer = calloc<Uint8>(size);
        _frameCapacity = size;
        size = _copyFrame(_handle, _frameBuffer, _frameCapacity, width, height, stride, sequence);
      }
      if (size <= 0 || width.value <= 0 || height.value <= 0) return null;
      return EngineFrame(
        width: width.value,
        height: height.value,
        stride: stride.value,
        sequence: sequence.value,
        pixels: Uint8List.fromList(_frameBuffer.asTypedList(size)),
      );
    } finally {
      calloc.free(width);
      calloc.free(height);
      calloc.free(stride);
      calloc.free(sequence);
    }
  }

  String _readString(_StringDart reader) {
    final required = reader(_handle, nullptr, 0);
    if (required <= 1) return '';
    final buffer = calloc<Uint8>(required).cast<Utf8>();
    try {
      reader(_handle, buffer, required);
      return buffer.toDartString();
    } finally {
      calloc.free(buffer);
    }
  }

  void _check(int result) {
    if (result < 0) throw StateError(lastError.isEmpty ? 'Error del motor' : lastError);
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    if (_frameBuffer != nullptr) calloc.free(_frameBuffer);
    _destroy(_handle);
  }
}
