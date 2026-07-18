# Flutter shell

This is the first UI shell for J2ME Revival. It intentionally knows only the
engine boundary: lifecycle, RGBA frames and virtual keys.

Build the Linux bridge from the repository root:

```bash
go build -buildmode=c-shared -o frontend/flutter/libj2me_ffi.so ./bridge/ffi
cd frontend/flutter
flutter pub get
flutter test
flutter run -d linux
```

The native bridge is the same boundary that will later be packaged for Android
and iOS. The Flutter app does not import emulator or JVM packages.
