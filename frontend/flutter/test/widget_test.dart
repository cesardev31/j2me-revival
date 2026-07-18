import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:j2me_revival/main.dart';

void main() {
  testWidgets('shows the initial engine state', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: GameSurface()));
    expect(find.text('Motor listo. Importa un JAR para comenzar.'), findsOneWidget);
    expect(find.text('Cargar JAR'), findsOneWidget);
  });
}
