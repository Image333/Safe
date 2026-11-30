import 'dart:io';

import 'package:flutter/services.dart';

import '../storage/camouflage_storage.dart';

class AppCamouflageService {
  static const _iosAlternateIconName = 'CalculatorIcon';
  static const _channel = MethodChannel('safe/app_icon');

  final CamouflageStorage _storage;

  AppCamouflageService({CamouflageStorage? storage})
      : _storage = storage ?? CamouflageStorage();

  Future<void> enableCalculatorCamouflage() async {
    await _storage.enableCalculatorCamouflage();
    await _applyIosCalculatorIcon();
  }

  Future<void> ensureCalculatorCamouflageApplied() async {
    if (!await _storage.isCalculatorCamouflageEnabled()) return;
    await _applyIosCalculatorIcon();
  }

  Future<void> disableCalculatorCamouflage() async {
    await _storage.disableCalculatorCamouflage();
    if (!Platform.isIOS) return;

    try {
      if (await _supportsAlternateIcons()) {
        await _channel.invokeMethod<void>('setAlternateIconName', null);
      }
    } catch (_) {}
  }

  Future<bool> _supportsAlternateIcons() async =>
      await _channel.invokeMethod<bool>('supportsAlternateIcons') ?? false;

  Future<void> _applyIosCalculatorIcon() async {
    if (!Platform.isIOS) return;

    try {
      if (!await _supportsAlternateIcons()) return;

      final current =
          await _channel.invokeMethod<String>('getAlternateIconName');
      if (current == _iosAlternateIconName) return;

      await _channel.invokeMethod<void>(
        'setAlternateIconName',
        _iosAlternateIconName,
      );
    } catch (_) {}
  }
}
