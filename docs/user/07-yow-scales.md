# Shared scales that run YOW firmware {#yow-scales-user}

A scale that runs [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware sends its weigh-ins straight to DexaFix, not to Withings. A household can share it. Your administrator sets the scale up (see [Scales that run YOW firmware](../admin/12-yow-scales.md)); you only need to be a member of it. The DEXA correction of its readings works as for your other scale readings.

The pages are under your name in the header, **Scales**. There is also a link on the Settings page.

## Your slot on the scale {#yow-slot}

The scale knows you by a **slot**: a short name of up to three letters or digits that it shows, and, on some models, the screens you see. It recognises you by your weight, and needs your height, birth date and sex to compute body composition, so enter them in your profile. An administrator or an owner of the scale can change your short name and screens.

## Invitations and consent {#yow-invitations}

An invitation waits on your Scales page until you **Accept** or **Decline** it. If you accept, the owners of the scale can see and move the readings taken on that scale. They see nothing else: not your other readings, estimates or DEXA scans. You can leave at any time with **Leave scale**; your readings stay yours. The last owner cannot leave while other members remain. An invitation that you do not answer is removed after 30 days.

## Weigh-ins to claim {#yow-claim}

A weigh-in goes to you directly only when the scale names exactly you. Otherwise it is kept without an owner: the scale named nobody or two people, its clock was wrong, or that day already has a reading from another source. When the scale named you as a possible owner, it is listed under **Weigh-ins to claim**:

- **This was me** adds it to your readings.
- **Not me** takes it off your list.

Only an owner of the scale sees the weight of such a weigh-in. They are deleted after 30 days, unless your administrator set another period.

## Readings moved to you {#yow-received}

An owner can give you a reading that the scale assigned to the wrong person. It is listed under **Readings moved to you** for 90 days. **Not me** sends it back to the weigh-ins without an owner.

The **Notices** list tells you about such changes, invitations and role changes. Mark them read one by one or all at once.

## Scale owners {#yow-scale-owners}

A scale has at least one owner. The name of a scale you own, on your Scales page, opens its page. An owner can:

- see the members, and the readings taken on this scale in the last 90 days by current members (weight and fat percentage only). The member's account activity shows, at most once a day, that an owner looked;
- invite someone by user name or e-mail address. The answer is the same whether or not the account exists. Every owner is told when someone accepts;
- withdraw an invitation that was not answered, by typing the same user name or e-mail address. The answer is again the same whatever was there. A person who declined cannot be invited again for 30 days;
- remove a member, change a short name or screens, and make a member an owner or not;
- assign a weigh-in without an owner, of the last 90 days, to a member;
- move readings between members.

An owner cannot see other readings, DEXA scans, estimates or other scales.

### Moving a reading to the right person {#yow-move}

1. Open the scale's page.
2. Check the readings, choose the member under **Move to**, and enter your password (leave it empty if you sign in without one and signed in recently).
3. Choose **Move checked readings**.

At most 50 readings at a time and 200 a day. Both people are told. A reading that was moved shows **Moved from** and a **Move back** button, which needs the password too. With two-step verification on, moving also asks for a code; enter it and move the readings again.

## Where your readings show up {#yow-readings}

In your scale readings and measurements, with the source `YOW scale`, and in the estimates. The extra values a Body Smart records (impedance and phase) are stored but not used yet.

## Privacy {#yow-privacy}

Readings are encrypted like your other readings (see [Encryption and privacy](05-privacy-and-encryption.md)). The scale receives your short name, screens, height, age, sex and the weight it recognises you by. Nothing goes to Withings.

## Troubleshooting {#yow-help}

| Problem | What to check |
| --- | --- |
| The scale does not show your name | You must have accepted the invitation and have a slot. |
| A weigh-in does not appear | Look under **Weigh-ins to claim**, or ask an owner to check the scale's page. |
| The wrong person was picked | An owner moves the reading, or the person who got it uses **Not me** if it was moved or assigned to them. |
| No body composition | Enter your height and birth date in your profile. |
