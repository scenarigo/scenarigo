------------------------------ MODULE MCPlain ------------------------------
(* A tree without retry policies: root -> a, b; a -> a1, a2.                *)
EXTENDS Slots

MCNodes == {"root", "a", "b", "a1", "a2"}
MCParent == [n \in MCNodes |->
               CASE n = "root" -> None
                 [] n \in {"a", "b"} -> "root"
                 [] OTHER -> "a"]
MCKids == [n \in MCNodes |->
             CASE n = "root" -> <<"a", "b">>
               [] n = "a" -> <<"a1", "a2">>
               [] OTHER -> <<>>]
MCPolicy == {}
MCAttempt == {}
=============================================================================
