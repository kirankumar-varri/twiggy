# Mobile On-Phone Test Script (Compact Preview APK)

Use this script to test the installed Android **preview APK** pointed at your deployed **HTTPS Render URL** (`EXPO_PUBLIC_USE_MOCK=false`, no LAN IP, no cleartext).

## Install the APK
1. Download the APK from EAS into a git-ignored folder (e.g. `.coord/builds/twiggy-genie.apk`).
2. Verify checksum:
   ```powershell
   Get-FileHash .coord/builds/twiggy-genie.apk -Algorithm SHA256
   ```
3. Install using either:
   - **Direct transfer:** Copy the `.apk` to your Android phone, tap it, allow *Install unknown apps* for your file manager/browser, and confirm install.
   - **ADB over USB:** Enable *Developer options → USB debugging*, then run `adb install -r .coord/builds/twiggy-genie.apk`.

## End-to-End On-Phone Checklist
1. **Sign up / Sign in:** Create a fresh account. Confirm you land on Discovery and remain signed in after force-closing and reopening (session token lives in Expo SecureStore only).
2. **Profile restrictions:** Set diet to **Veg** (or **Jain**), add allergen **peanut**, set a budget (e.g. ₹400), and save a delivery address.
3. **Discovery & hidden-dish notice:** Open a restaurant menu. Verify:
   - Restaurant descriptions render as **plain text only** (no HTML formatting or clickable injected links).
   - Flagged restaurants (e.g. `R041`) show the neutralized-text warning banner.
   - Menus with unverified allergen dishes show the exact notice **`"N dish(es) hidden (M allergen info unverified)"`**.
   - Tapping **Show unsafe** → **View why this dish is blocked** opens the reasons sheet.
4. **Genie chat streaming & inline tracking:** Open **Genie** and ask: *"Order a spicy veg dish under ₹300, no peanuts."* Verify:
   - Tokens stream smoothly without buffering or cutting off before 45s.
   - Collapsible tool-call trace shows `search_restaurants` → `get_menu` → `add_to_cart` → `preview_order`.
   - **No order is placed automatically.**
5. **Explicit approval sheet:** Open Checkout / Approval sheet. Verify:
   - Exact items, quantities, address, full INR price breakdown (items, packaging, delivery, 5% GST, payable total), and 5-minute countdown appear.
   - Double-tapping **Approve & place order** submits only **once**.
   - For orders **`> ₹2,000`**, confirm the **second explicit confirmation step** is required before placing.
   - Confirm no "ordered" confirmation appears until the server returns an order ID.
6. **Order tracking & cancel cutoff:** After placement, verify:
   - Status timeline starts at `PLACED` and shows ETA with basis label (`estimate` / `city_fallback`).
   - Inline `order_tracking` updates appear in chat when tracking/cancelling.
   - **Cancel order** is visible before `OUT_FOR_DELIVERY` and **disappears once status reaches `OUT_FOR_DELIVERY`**.
7. **Error recovery & hygiene:** Verify expired previews refresh cleanly, offline banner appears in airplane mode, and switching to Settings lets you view/revoke tokens safely.

> **Status note:** Automated unit tests (`18/18`) and TypeScript checks pass; the physical on-device run above should be completed after the APK is built against your live Render URL.
