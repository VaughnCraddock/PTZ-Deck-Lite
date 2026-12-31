# Lutron Caséta

In Settings, enable Lutron under **Lutron Caséta · Hub pairing**. On the same trusted LAN as the hub, choose **Find hub** or enter the hub's private IPv4 address. Choose **Pair hub**, then press the small button on the back of the hub once when prompted. Pairing times out after two minutes. Use the test selector to verify a light by name.

In the key editor, select **Lutron · Toggle**, **Lutron · Turn on** or **Lutron · Turn off**, select a light, and apply the change. Toggle reads the current level. On sets a dimmer to 100%. The live background replaces custom key artwork while a lighting action is assigned. The physical keys follow hub events and web previews follow the normal status refresh.

The controller saves the enable flag, address and bond separately in lutron.dat beside settings.json. Windows uses current-user DPAPI. Other platforms use an owner-only file. Disabling disconnects the session and retains the bond. Re-enable to refresh the device list. Pair again if you move to a new PC or the hub's IP changes. Button assignments store hub-local zone IDs, so check them after replacing a hub or importing another layout.

The app's existing network access setting also applies to lighting controls. Use a trusted network or turn network access off for laptop-only use. Local discovery uses mDNS and the bridge uses TCP 8083 for pairing and TCP 8081 for control.

See frontend/components/lutron-notices.txt for dependency notices and the upstream note about the pairing identity. Tests use a simulated bridge. For hardware verification, test both directions at the wall and deck, restart the app to check reconnection, then disable lighting and check that the old key is inert.
