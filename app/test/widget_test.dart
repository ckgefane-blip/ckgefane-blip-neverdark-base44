import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/ui/app.dart';

void main() {
  testWidgets('NeverdarkApp boots cleanly', (WidgetTester tester) async {
    await tester.pumpWidget(const ProviderScope(child: NeverdarkApp()));
    await tester.pump(const Duration(seconds: 3));
    await tester.pumpAndSettle();
    expect(find.byType(NeverdarkApp), findsOneWidget);
  });
}
