# Mobile Manual Phone Test Script (Expo Go on LAN)

No Android emulator or USB device is attached in the build environment. Use this script on a physical Android/iOS phone with **Expo Go** on the same Wi-Fi network as the dev PC.

## Setup
- Dev PC Wi-Fi LAN IP: `<LAN-IP>` (find via `ipconfig` on Windows)
- Backend: `http://<LAN-IP>:8080` (`twiggyd` backed by Neon `twiggy-test`)
- Mobile config: git-ignored `mobile/.env.local` set to `EXPO_PUBLIC_API_URL=http://<LAN-IP>:8080`
- Expo dev server: `exp://<LAN-IP>:8081`
- If your phone cannot reach port `8080` or `8081`, run in **elevated PowerShell**:
  ```powershell
  New-NetFirewallRule -DisplayName "Twiggy Dev 8080-8081" -Direction Inbound -Protocol TCP -LocalPort 8080,8081 -Action Allow -Profile Private
  ```
- If campus/hotel Wi-Fi blocks client-to-client LAN traffic, restart Expo with `npx expo start --tunnel`.

## End-to-End Verification Checklist
1. **Sign up / Sign in:** Create a fresh account in Bengaluru. Verify the app lands on the discovery tab and stays signed in after reloading (token stored in Expo SecureStore only).
2. **Profile:** Set diet to **Veg**, add allergen **peanut**, set budget (e.g. ₹400), and save an address.
3. **Restaurant list & menu:** Open a restaurant. Confirm:
   - Description renders as **plain text** (no HTML/links clickable).
   - Flagged restaurants (e.g. `R041`) show the neutralized-text warning banner.
   - Hidden-dish bar shows `"N dish(es) hidden (M allergen info unverified)"` when unverified allergen dishes exist.
   - Tapping **Show unsafe** → **View why this dish is blocked** opens the reasons sheet.
4. **Chat ordering (Genie):** Open the **Chat** tab and ask: *"Order a spicy veg dish under ₹300, no peanuts."* Confirm:
   - Tokens stream incrementally without freezing or timing out.
   - Collapsible tool-call trace shows `search_restaurants` → `get_menu` → `add_to_cart` → `preview_order`.
   - No order is placed automatically.
5. **Approval sheet:** Open Checkout / Approval sheet. Confirm:
   - Exact items, quantities, address, full paise-derived INR breakdown (subtotal, packaging, delivery, 5% GST, payable total), and 5-minute countdown appear.
   - Double-tapping **Approve & place order** submits only once.
   - For orders `> ₹2,000`, verify the **second explicit confirmation step** appears before placing.
6. **Order tracking & cancel:** After the server returns the confirmed order ID, verify the status timeline displays `PLACED` and ETA with basis label (`estimate` / `city_fallback`). Tap **Cancel order** and confirm status transitions to `CANCELLED`.
