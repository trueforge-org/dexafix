# Shared scales that run YOW firmware {#yow-scales-user}

A scale that runs [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware sends its weigh-ins straight to DexaFix, not to Withings. The people of a household share it. Your administrator sets the scale up (see [Scales that run YOW firmware](../admin/12-yow-scales.md)); you only need to be a member of the household. The DEXA correction of its readings works as for your other scale readings.

Both pages are under your name in the header: **Households** for the members and the scales, and **Scales** for your slots, weigh-ins and notices.

## Households {#households}

A **household** is a group of users who share scales. It has owners and members, and a scale belongs to at most one household. You can be in more than one. A household holds at most 8 people and 8 scales.

Who may create a household is up to your administrator: by default only administrators, otherwise any user, who can then own at most 3. **Create a household** on the Households page shows only when you may. You become its owner.

A household's page lists its members and scales. A member sees the owners and themselves, and the label, time zone, last sync and state of each scale.

## Invitations and consent {#yow-invitations}

An invitation waits on your Households page until you **Accept** or **Decline** it. It is for the whole household: all its scales, now and later. If you accept:

- the owners can see and move the readings taken on the household's scales;
- your name, height, age, sex and latest weight are sent to those scales;
- an owner who set up a scale could technically read the list of people on it.

The owners see nothing else: not your other readings, estimates or DEXA scans. You can leave at any time with **Leave household**. That takes you off all its scales, and your readings stay yours. An invitation that you do not answer is removed after 30 days.

## Your slot on the scale {#yow-slot}

Each scale knows you by a **slot**: a short name of up to three letters or digits that it shows, and, on some models, the screens you see. You get one on every scale of the household when you join. The scale recognises you by your weight, and needs your height, birth date and sex to compute body composition, so enter them in your profile. An owner or an administrator can change your short name and screens.

## Weigh-ins to claim {#yow-claim}

A weigh-in goes to you directly only when the scale names exactly you. Otherwise it is kept without an owner: the scale named nobody or two people, its clock was wrong, or that day already has a reading from another source. When the scale named you as a possible owner, it is listed under **Weigh-ins to claim**:

- **This was me** adds it to your readings.
- **Not me** takes it off your list.

Only an owner of the scale sees the weight of such a weigh-in. They are deleted after 30 days, unless your administrator set another period.

## Readings moved to you {#yow-received}

An owner can give you a reading that the scale assigned to the wrong person. It is listed under **Readings moved to you** for 90 days. **Not me** sends it back to the weigh-ins without an owner.

The **Notices** list on your Scales page tells you about such changes, invitations and role changes. Mark them read one by one or all at once.

## Household owners {#yow-scale-owners}

### Members and roles {#household-roles}

On the household's page, an owner can:

- invite someone by user name or e-mail address. The answer is the same whether or not the account exists. Every owner is told when someone accepts. You can send at most 10 invitations a day;
- withdraw an invitation that was not answered, by typing the same user name or e-mail address. The answer is again the same whatever was there. A person who declined cannot be invited again for 30 days;
- remove a member;
- make a member an owner, or take the role away;
- rename or delete the household. Deleting it removes its scales. The readings stay with their people.

Changing who is an owner, removing an owner, deleting the household and removing a scale need your password again (leave it empty if you sign in without one and signed in recently). With two-step verification on, they also ask for a code. Enter it, then make the change again.

The last owner cannot leave while other members remain. Make someone else an owner first, or delete the household.

### The household's scales

On the same page, an owner changes a scale's label and time zone, switches its syncing on or off, asks for its settings to be captured from Withings again (not every model has this), or removes it. **Add a scale** leads to the page for setting one up.

The name of a scale you own, on your Scales page, opens its page, also reached by **Slots and readings** on the household's page. There an owner can:

- see the members, and the readings taken on this scale in the last 90 days by current members (weight and fat percentage only). The member's account activity shows, at most once a day, that an owner looked;
- change a member's short name or screens;
- assign a weigh-in without an owner, of the last 90 days, to a member;
- move readings between members.

An owner cannot see other readings, DEXA scans, estimates or other households.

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
| The scale does not show your name | You must have accepted the household's invitation and have a slot. |
| A weigh-in does not appear | Look under **Weigh-ins to claim**, or ask an owner to check the scale's page. |
| The wrong person was picked | An owner moves the reading, or the person who got it uses **Not me** if it was moved or assigned to them. |
| No body composition | Enter your height and birth date in your profile. |
