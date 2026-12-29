// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using Microsoft.UI.Dispatching;
using Windows.Devices.Bluetooth;
using Windows.Devices.Bluetooth.GenericAttributeProfile;
using Windows.Devices.Radios;
using Windows.Security.Cryptography;

namespace RawPhotosSync;

/// <summary>Wakes Rawzy on iPhones nearby over Bluetooth, because iOS suspends it when it isn't on the
/// screen. Each linked iPhone connects to a service of its own, the bell, and stays connected; the core
/// says when to ring (../core/bell.go). Nothing else goes over Bluetooth. Used only from the window's
/// thread.</summary>
/// <param name="says">Told what an iPhone does with its bell: "offered" once it is there, "near", "gone", "called", or "at" and its address.</param>
/// <param name="changed">Told when <see cref="Works"/> changed.</param>
sealed class Bell(DispatcherQueue window, Action<string, string> says, Action changed)
{
    sealed record Hung(GattServiceProvider Service, GattLocalCharacteristic Clapper) { public bool Heard; }

    /// <summary>The same in every service, and in ../mac/Bell.swift.</summary>
    static readonly Guid Clapper = new("5B0C8F2E-7A41-4D0B-9C63-52A77E0D1B96");
    /// <summary>Every Rawzy Companion offers this empty service, because iOS shows only computers with a
    /// number that it knows beforehand when an iPhone looks for one to connect to.</summary>
    static readonly Guid Door = new("5B0C8F2E-7A41-4D0B-9C63-52A77E0D1B95");
    /// <summary>iOS lets an app run for about ten seconds after each ring.</summary>
    static readonly TimeSpan Every = TimeSpan.FromSeconds(4), LookAgain = TimeSpan.FromMinutes(1);

    readonly Dictionary<string, Hung> _hung = [];
    IReadOnlyList<string> _bells = [], _ringing = [];
    GattServiceProvider? _door;
    DispatcherQueueTimer? _timer, _check;
    bool _hanging;

    /// <summary>False when this PC has no Bluetooth, can't offer services, or has it turned off.</summary>
    public bool Works { get; private set; } = true;

    public void Offer(IReadOnlyList<string> bells, IReadOnlyList<string> ring)
    {
        if (!bells.SequenceEqual(_bells))
        {
            _bells = bells;
            Hang();
            // Bluetooth can be turned on later, and advertising ends when it is turned off
            _check ??= Timer(LookAgain, Hang);
        }
        if (ring.SequenceEqual(_ringing)) return;
        var before = _ringing;
        _ringing = ring;
        Send(0, before.Except(ring));   // so that those iPhones can sleep again
        Send(1, ring.Except(before));
        _timer ??= Timer(Every, () => Send(1, _ringing));
        if (ring.Count > 0) _timer.Start(); else _timer.Stop();
    }

    /// <summary>For a core that has just started.</summary>
    public void TellAgain()
    {
        foreach (var (bell, hung) in _hung)
        {
            says(bell, "offered");
            if (hung.Heard) says(bell, "near");
        }
    }

    DispatcherQueueTimer Timer(TimeSpan every, Action tick)
    {
        var timer = window.CreateTimer();
        timer.Interval = every;
        timer.Tick += (_, _) => tick();
        timer.Start();
        return timer;
    }

    async void Send(byte value, IEnumerable<string> bells)
    {
        var data = CryptographicBuffer.CreateFromByteArray([value]);
        foreach (string bell in bells.ToList())
            if (_hung.TryGetValue(bell, out var hung) && hung.Heard)
                try { await hung.Clapper.NotifyValueAsync(data); }
                catch (Exception) { }   // it left just now, or Bluetooth was turned off
    }

    /// <summary>Makes the services what they should be now.</summary>
    async void Hang()
    {
        if (_hanging) return;
        _hanging = true;
        try
        {
            bool works = await CanAsync();
            foreach (var (bell, hung) in _hung.ToList())
                if (!works || !_bells.Contains(bell) || Ended(hung.Service))
                    TakeDown(bell, hung);
            if (_door != null && (!works || _bells.Count == 0 || Ended(_door)))
            {
                try { _door.StopAdvertising(); } catch (Exception) { }
                _door = null;
            }
            if (works && _bells.Count > 0 && _door == null) works = await OpenDoorAsync();
            if (works)
                foreach (string bell in _bells.ToList())
                    if (!_hung.ContainsKey(bell)) works &= await HangAsync(bell);
            if (works == Works) return;
            Works = works;
            changed();
        }
        catch (Exception) { }   // Bluetooth's driver can fail in many ways; the next minute it tries again
        finally { _hanging = false; }
    }

    static bool Ended(GattServiceProvider service) =>
        service.AdvertisementStatus is GattServiceProviderAdvertisementStatus.Stopped or GattServiceProviderAdvertisementStatus.Aborted;

    static readonly GattServiceProviderAdvertisingParameters Openly = new() { IsConnectable = true, IsDiscoverable = true };

    async Task<bool> OpenDoorAsync()
    {
        var made = await GattServiceProvider.CreateAsync(Door);
        if (made.Error != BluetoothError.Success) return false;
        _door = made.ServiceProvider;
        _door.StartAdvertising(Openly);
        return true;
    }

    static async Task<bool> CanAsync()
    {
        var adapter = await BluetoothAdapter.GetDefaultAsync();
        if (adapter is not { IsLowEnergySupported: true, IsPeripheralRoleSupported: true }) return false;
        return await adapter.GetRadioAsync() is { State: RadioState.On };
    }

    async Task<bool> HangAsync(string bell)
    {
        var made = await GattServiceProvider.CreateAsync(new Guid(bell));
        if (made.Error != BluetoothError.Success) return false;
        var clapper = await made.ServiceProvider.Service.CreateCharacteristicAsync(Clapper, new GattLocalCharacteristicParameters
        {
            CharacteristicProperties = GattCharacteristicProperties.Notify | GattCharacteristicProperties.Write,
            WriteProtectionLevel = GattProtectionLevel.Plain,
        });
        if (clapper.Error != BluetoothError.Success) return false;
        var hung = new Hung(made.ServiceProvider, clapper.Characteristic);
        hung.Clapper.SubscribedClientsChanged += (c, _) => window.TryEnqueue(() => Listeners(bell, hung, c.SubscribedClients.Count > 0));
        hung.Clapper.WriteRequested += async (_, e) =>   // the sync button on the iPhone, a 1, or a 2 and where it is on the Wi-Fi
        {
            var deferral = e.GetDeferral();
            try
            {
                if (await e.GetRequestAsync() is not { } request) return;
                CryptographicBuffer.CopyToByteArray(request.Value, out byte[] value);
                if (request.Option == GattWriteOption.WriteWithResponse) request.Respond();
                string what = value is [2, ..] ? "at " + System.Text.Encoding.UTF8.GetString(value, 1, value.Length - 1) : "called";
                window.TryEnqueue(() => says(bell, what));
            }
            catch (Exception) { }   // it left before the answer
            finally { deferral.Complete(); }
        };
        _hung[bell] = hung;
        hung.Service.StartAdvertising(Openly);
        says(bell, "offered");
        return true;
    }

    void Listeners(string bell, Hung hung, bool some)
    {
        if (hung.Heard == some || !_hung.TryGetValue(bell, out var now) || now != hung) return;
        hung.Heard = some;
        says(bell, some ? "near" : "gone");
        if (some && _ringing.Contains(bell)) Send(1, new[] { bell });
    }

    void TakeDown(string bell, Hung hung)
    {
        _hung.Remove(bell);
        try { hung.Service.StopAdvertising(); } catch (Exception) { }
        if (hung.Heard) says(bell, "gone");
    }
}
