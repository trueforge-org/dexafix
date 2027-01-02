# Shared scales that run YOW firmware {#yow-scales-user}

A scale that runs [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware sends its weigh-ins straight to DexaFix, not to Withings. The people of a household share it. An owner of the household, or your administrator, [sets the scale up](#yow-owner-setup); to use it you only need to be a member of the household. The DEXA correction of its readings works as for your other scale readings.

Both are under your name in the header: **Households** for the members and the devices, and **My devices** for your slots, weigh-ins and notices.

## Households {#households}

A **household** is a group of users who share scales. It has owners and members, and a scale belongs to at most one household. You can be in more than one. A household holds at most 8 people and 8 scales.

Who may create a household is up to your administrator: by default only administrators, otherwise any user, who can then own at most 3. **Create a household** on the Households page shows only when you may. You become its owner.

An owner's household has four tabs:

| Tab | What is on it |
| --- | --- |
| **Overview** | Weigh-ins to assign, problems (a failed capture, a person with missing profile data), short lists of devices and people, and **Add a device** |
| **People** | One row per person, with a folded **Manage**; invitations; guest and child profiles |
| **Devices** | One row per scale or Sleep mat, each with **Open** for its own page; the YourOwnWeigh history import |
| **Settings** | Rename, leave or delete the household |

A member who is not an owner sees one page: the owners and themselves, the label, time zone, last sync and state of each scale and Sleep mat, and **Leave household**.

## Invitations and consent {#yow-invitations}

An invitation waits on your Households page until you **Accept** or **Decline** it. It is for the whole household: all its scales, now and later. If you accept:

- the owners can see and move the readings taken on the household's scales;
- the owners can write readings into your account, by giving you a weigh-in without an owner or by [importing a YourOwnWeigh backup](#yow-import);
- your name, height, age, sex and latest weight are sent to those scales;
- an owner who set up a scale could technically read the list of people on it.

The owners see nothing else: not your other readings, estimates or DEXA scans. You can leave at any time with **Leave household**. That takes you off all its scales, and your readings stay yours. An invitation that you do not answer is removed after 30 days.

## Your slot on the scale {#yow-slot}

Each scale knows you by a **slot**: a short name of up to three letters or digits that it shows, and, on some models, the screens you see. You get one on every scale of the household when you join. The scale recognises you by your weight, and needs your height, birth date and sex to compute body composition, so enter your height, birth date and sex in your profile. An owner or an administrator can change your short name, screens and, on a Body+ and a Body Cardio, your body type (**Standard** or **Athlete**, the formula the scale calculates body fat with).

On models that offer a choice (the Body Smart, Body Cardio, Body+, Body Scan and WS-50), the screens have names and can be turned off or reordered. A screen can also control a measurement: turning it off can stop the scale recording that measurement. On a Body+ or Body Smart at least one of Body fat, Body water, Bone mass or Muscle mass is needed for body composition; without one the scale records weight only. A person outside the scale's age, height or weight limits for body composition keeps the basic display regardless of the saved choice. On a Body Scan, the pacemaker setting is separate from the pacemaker feature listed in the scale's feature summary. DexaFix shows the features it will send, not confirmation that the scale applied them; none of these settings has been tested on hardware, and the pacemaker setting does not replace medical guidance. Owners and administrators can also set the Body+ and Body Cardio setup settings (impedance and gravity) on the scale's page. **My devices** shows the short name, effective screens, body type and, on a Body Scan, the pacemaker setting and feature summary saved for you. Only an owner or an administrator can edit them.

**A scale is told about you only when it has your height, birth date, sex and weight.** It would take a missing one as zero, and a missing sex as male. A scale knows only male and female, so **intersex** is sent as male. Until then your name is not on the scale, and the household's page and the scale's page say what is missing. The weight comes from your latest reading: if you have none yet, [add one by hand](06-scans-and-readings.md#scale-page), or ask an administrator to type a weight on your slot (in the administrator's [units](01-using-the-app.md#units)). While this holds for everybody, a WBS13 or WBS05 cannot sync at all, as with no one on it. A person the scale already had from Withings stays on it, with the values captured there where yours are missing.

## Weigh-ins to claim {#yow-claim}

A weigh-in goes to you directly only when the scale names exactly you. Otherwise it is kept without an owner: the scale named nobody or two people, its clock was wrong, or that day already has a reading from another source. When the scale named you as a possible owner, it is listed under **Weigh-ins to claim**:

- **This was me** adds it to your readings.
- **Not me** takes it off your list.

Only an owner of the household sees the weight of such a weigh-in. They are deleted after 30 days, unless your administrator set another period.

## Readings moved to you {#yow-received}

An owner can give you a reading that the scale assigned to the wrong person. It is listed under **Readings moved to you** for 90 days. **Not me** sends it back to the weigh-ins without an owner.

The **Notices** list on your **My devices** page tells you about such changes, invitations and role changes. Mark them read one by one or all at once.

## Household owners {#yow-scale-owners}

### Members and roles {#household-roles}

On the household's **People** tab, an owner can:

- invite someone by user name or e-mail address. The answer is the same whether or not the account exists. Every owner is told when someone accepts. You can send at most 10 invitations a day;
- withdraw an invitation that was not answered, by typing the same user name or e-mail address. The answer is again the same whatever was there. A person who declined cannot be invited again for 30 days;
- remove a member;
- make a member an owner, or take the role away;
- rename or delete the household, on the **Settings** tab. Deleting it removes its scales. The readings stay with their people.

Changing who is an owner, removing an owner, deleting the household and removing a scale do not ask for your password again. With two-step verification on, they ask for a code. Enter it, then make the change again.

The last owner cannot leave while other members remain. Make someone else an owner first, or delete the household.

### Weigh-ins without an owner {#household-weigh-ins}

A weigh-in that a scale could not give to one person waits for an owner of the household. Every owner can deal with it.

- The **Households** page shows how many wait in each household you own, as **3 to assign**.
- The household's **Overview** lists them for all its scales together, newest first, with the scale, the time, the weight and why it has no owner: the scale could not tell who it was, its clock was wrong, that day already has a reading from another source, or somebody sent it back.
- Choose a member under **Assign to** and then **Assign**. The member is told and can send it back.
- **Delete** removes a weigh-in that nobody should keep, such as a guest's, without waiting for it to expire. The page asks first. A deleted weigh-in cannot be brought back.

The list holds the weigh-ins of the last 90 days that are still kept (see [Weigh-ins to claim](#yow-claim)), 50 to a page. If a scale's weigh-ins cannot be read, the page says so and shows those of the other scales. Members who are not owners do not see this list.

### Guest and child profiles {#household-profiles}

A profile is a person of the household who cannot sign in, such as a child or a regular guest. An owner adds one under **Guest and child profiles** on the **People** tab, with a name and, for the scales, a height, birth date and sex. A birth date must give an age of at least 1 (your own account needs 5).

- A profile counts among the household's 8 members and gets a slot on its scales, under the same rules as anybody: **a scale is told about it only when it has a height, birth date, sex and weight.** The weight comes from a weigh-in, so let the person step on the scale once and assign that [weigh-in](#household-weigh-ins) to them.
- Owners assign and move weigh-ins to a profile as to a member.
- Only the household's owners see its readings, on the profile's page, and they can delete a wrong one there. Administrators see that the profile exists, not its readings.
- A profile has no password, passkey, e-mail address or API access. It cannot be invited, made an owner or moved to another household. It is not part of an owner's data export.
- **Remove** deletes the profile and all its readings for good, after you confirm. Deleting the household does the same. So does deleting the account of the last person in the household who can sign in.

### The page of a device

Each scale and each Sleep mat has a page of its own. Open it from the household's **Devices** tab or **Overview**; a scale or Sleep mat of a household you own also opens from **My devices**.

On a scale's page an owner can:

- see the members, and the readings taken on this scale in the last 90 days by current members (weight and fat percentage only). The member's account activity shows, at most once a day, that an owner looked;
- change a member's short name, screens or body type;
- assign a weigh-in without an owner, of the last 90 days, to a member, or delete it;
- move readings between members;
- under **Name and sync**, change the label and time zone, switch syncing on or off, or ask for the settings to be captured from Withings again (not every model has this);
- **Remove this scale**.

A Sleep mat's page has its own name, sync and settings, the sleeper mappings and the unassigned nights.

An owner cannot see other readings, DEXA scans, estimates or other households.

### Moving a reading to the right person {#yow-move}

1. Open the scale's page.
2. Check the readings, choose the member under **Move to**.
3. Choose **Move checked readings**.

At most 50 readings at a time and 200 a day. Both people are told. A reading that was moved shows **Moved from** and a **Move back** button, which needs the password too. With two-step verification on, moving also asks for a code; enter it and move the readings again.

## Add a device {#yow-owner-setup}

An owner of a household can add a scale or a Sleep mat to it. Choose **Add a device** on **My devices**, the household, **Add data** or Home. The page drives the **DexaFix bridge**, a small program that runs on a computer with Bluetooth near the device ([download and use](#yow-owner-bridge-program)).

First you choose:

1. **What:** a scale or a Sleep mat.
2. **Where:** the household. With one household, it is already selected. If you may, you can create one here (**Create and continue**). If you own none and may not create one, the page says whom to ask, and shows an invitation that waits for your answer.

For a scale, your administrator must have turned YOW scales on and set their public address. A Sleep mat needs more, see [Sleep mats](#yow-owner-sleep).

**Not tried against a real scale, Sleep mat or Bluetooth hardware yet.** Flashing replaces the device's firmware. It can leave it unusable, and DexaFix cannot undo it. Read [YOW's documentation](https://github.com/tomanthony/YourOwnWeigh) first, use fresh batteries and do not interrupt an update.

Then the wizard shows one step at a time, with **Back** and **Next** and a bar that shows what is happening, the errors, **Cancel** and, when a step can be retried, **Try again**. The less common controls are folded under **Advanced** in each step.

1. **Bridge.** Choose **Make invitation**, copy it and paste it into the bridge. It is valid for 10 minutes and works once. The bridge is yours alone and belongs to this household. You can keep one paired for each household you own, all at once: add a device to each household, and run a separate copy of the bridge for each, with its own `--state-dir` (not tried yet). The page also names the other households you have a bridge paired for. A pairing lasts 7 days; **End the pairing** ends it at once. Changing or resetting your password ends all your pairings and open invitations too, so make a new invitation afterwards. **Forget pairing** in the DexaFix bridge only removes it from that computer, so also choose **End the pairing** here.
2. **Find.** Put the device in setup mode, **Scan**, then **Connect**. The page checks it. Bluetooth Classic models (WS-30, WS-50, a Body on firmware 551) are under **Advanced**.
3. **Firmware.** When the device already runs YOW firmware, the page says so: choose **Continue**. Otherwise choose **Install firmware** to let the server prepare the image, type `FLASH` and choose **Confirm and install**. After the install, the page finds, connects and checks the device again by itself. **Advanced** has the recipe choice (the set-up build for a Sleep mat, or the default otherwise, is preselected; hidden when there is only one). You can install a YOW release DexaFix knows, including a non-default one; a recipe marked custom or candidate shows a warning: not yet tested on hardware. The server may first have to download and patch the image, which the page shows. If it says the image is not there yet, try again later or ask your administrator.
4. **Wi-Fi.** A 2.4 GHz WPA2 network. **Connect the scale to Wi-Fi** first sets the server (your DexaFix server's public address, which you cannot change) and then joins the network. The password goes through the server to the bridge and is not kept. A Body Scan (WBS08) needs its `df2` firmware (preselected in step 3) for this; stock firmware and `df1` have no set-server command over Bluetooth and rely on DNS redirection.
5. **Name.** Name and time zone (filled in), then **Add and finish**. This sets the clock (not on a Sleep mat), adds the device to the household and completes the set-up. For a Sleep mat the page then waits about two minutes for the mat's first check-in: it says that set-up is complete only when the mat checked in. Otherwise check that the mat can reach the server name from its network, and choose **Check again**. Then choose **Disconnect**.

A step that fails stops and says which part failed; **Try again** goes on at that part. An install, and adding a device whose outcome is unknown, are never sent again. After a reload or the two-step code page, the wizard opens at the step it can tell is next.

The WS-30 and WS-50 speak only plain HTTP. When your server's address is HTTPS, you cannot set them up: ask your administrator. An administrator is also the one to install an image of their own or one DexaFix does not know.

With two-step verification on, the page asks for a code when a step needs one. Enter it, then do the step again. The other owners of the household are told when you pair a bridge, install firmware or set the server.

### Sleep mats {#yow-owner-sleep}

Choose **Sleep mat** under **What**. The wizard lists what must be in place before it works:

- your administrator has turned YOW scales on and set their public address (today's bridge needs both to pair), and set the server's base URL;
- your administrator has turned Sleep mat traffic on and set a Sleep mat host name;
- you own the household the mat goes into;
- your DexaFix bridge is the current version, which supports Sleep mats.

The mat must be new or factory-reset: see [Withings Sleep mats](../admin/13-wsm02-sleep-mats.md#wsm02-firmware). This has been tested with a simulated mat only.

### Changing Wi-Fi or server later {#yow-owner-sleep-change}

On the Sleep mat's page, **Change Wi-Fi or server** changes its Wi-Fi network, the server it sends
to, or both, without setting the mat up again. Use the DexaFix bridge paired for that household,
keep the mat powered nearby, and enter a second-factor code if your account has one. Its readings
and sleepers stay with the mat. An administrator may need to do this if the server address itself
changes. This has not been tried on a real mat yet.

### The DexaFix bridge {#yow-owner-bridge-program}

Download the file for your computer from the [releases](https://github.com/trueforge-org/dexafix/releases) (Linux, Windows or macOS). The program is not signed, so Windows and macOS warn at the first start:

- **Linux:** extract the archive and run `dexafix-bridge`.
- **Windows:** extract the zip and start `dexafix-bridge.exe`. At "Windows protected your PC", choose **More info**, then **Run anyway**.
- **macOS:** unzip and open **DexaFix Bridge**. When it is blocked, open **System Settings**, **Privacy & Security**, and choose **Open Anyway**. Allow it to use Bluetooth.

Paste the invitation into the window and choose **Connect**. Keep the window open during the set-up. It does not close during a firmware update.

It works with Bluetooth LE scales and, on Linux, Windows and macOS, with Bluetooth Classic scales (a WS-30, a WS-50, or a Body/WBS06 on stock firmware 551). The Classic support has not been tried on real hardware yet, so a Classic scale may not be reachable yet.

**Not tried:** real scales and Bluetooth, these first-start steps, and how the window looks on Windows and macOS. The [administrator's guide](../admin/12-yow-scales.md#yow-bridge-program) has more.

## Import your YourOwnWeigh history {#yow-import}

An owner of a household can bring over the readings of a YourOwnWeigh server. In YourOwnWeigh, export a household backup (a `.json` file). On the household's **Devices** tab, choose **Import its history**.

1. Choose the file and **Preview**. Nothing is stored yet. The page lists each person in the file, how many weigh-ins and other measurements they have, the dates, and how many are left out.
2. Under **Import into**, choose a member of the household for each person, or **Skip**. Choose each member once. A [guest or child profile](#household-profiles) can be chosen too: add it first.
3. Choose **Import**. With two-step verification on, the page asks for a code first. Each member who got readings is told.

The readings get the source `YOW scale`, with the impedance and the other values the backup holds. An import only adds: a reading or measurement that is already there is counted as already there and never changed, so importing the same file again adds nothing twice. The backup does not say which fat method the scale used, so every imported reading gets the member's [default athlete mode](03-estimates.md#athlete-mode). A day that already has a reading from another source (typed in, or from Withings) keeps it: the weigh-in of the backup is left out, its other measurements are still stored. A reading you deleted comes back when you import again.

When the backup says a person's **body type** (standard or athlete), it is set for the chosen member on the household's scales that have the choice, where the member has a slot and no body type yet. A body type chosen in DexaFix stays. The result names how many scales got it. Without a slot, or on a scale without the choice, nothing is set.

Left out are readings that YourOwnWeigh gave to nobody, and those taken while the scale's clock was wrong. **Scales are not imported**, nor are their secrets or any password: [set up each scale](#yow-owner-setup) again. The file may be at most 10 MiB, with at most 25,000 readings and 100 people.

A backup holds your scales' secrets. Keep it safe, or delete it when you are done. DexaFix does not keep the file.

## Where your readings show up {#yow-readings}

In your scale readings and measurements, with the source `YOW scale`, and in the estimates. The extra values a Body Smart records (impedance and phase) are stored but not used yet.

## Privacy {#yow-privacy}

Readings are encrypted like your other readings (see [Encryption and privacy](05-privacy-and-encryption.md)). The scale receives your short name, screens, height, age, sex and the weight it recognises you by. Nothing goes to Withings.

## Troubleshooting {#yow-help}

| Problem | What to check |
| --- | --- |
| The scale does not show your name | You must have accepted the household's invitation and have a slot, and your height, birth date, sex and weight must be known (see [Your slot on the scale](#yow-slot)). |
| A weigh-in does not appear | Look under **Weigh-ins to claim**, or ask an owner to check the scale's page. |
| The wrong person was picked | An owner moves the reading, or the person who got it uses **Not me** if it was moved or assigned to them. |
| No body composition | Check your height, birth date and sex in your profile. |
