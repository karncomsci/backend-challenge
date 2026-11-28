# User Management

Manages the people who can sign in to the system and the records kept about them.

## Language

**User**:
A person known to the system, identified by a unique email address.
_Avoid_: Account, member, profile

**Registration**:
A person creating their own User without being signed in.
_Avoid_: Sign-up, onboarding

**User Creation**:
A signed-in User creating a User for someone else. It produces the same kind of User as Registration.
_Avoid_: Invite, add member

**Authentication**:
A User proving their identity with email and password in exchange for an Access Token.
_Avoid_: Login, sign-in

**Access Token**:
A time-limited proof of Authentication that a User presents to use protected operations.
_Avoid_: Session, API key
